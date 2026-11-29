package container

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	removedKeepFor  = 24 * time.Hour
	removedPerHost  = 20
	removedBuffered = 64
)

// RemovedRecords keeps the containers each host removed lately.
type RemovedRecords struct {
	mu     sync.Mutex
	byHost map[string][]RemovedContainer
	subs   map[chan<- struct{}]struct{}
	now    func() time.Time
}

func NewRemovedRecords() *RemovedRecords {
	return &RemovedRecords{byHost: map[string][]RemovedContainer{}, subs: map[chan<- struct{}]struct{}{}, now: time.Now}
}

// Removed is this process's record of removed containers.
var Removed = NewRemovedRecords()

// renamedAway matches the names a recreate parks the outgoing container under before
// its successor takes the real one: compose prefixes the short id, a Dozzle update
// appends -dozzle-old-<short id> (swap.OldName).
var renamedAway = regexp.MustCompile(`^[0-9a-f]{12}_|-dozzle-old-[0-9a-f]{12}$`)

// baseName is the name a container ran under before a recreate moved it aside.
func baseName(name string) string {
	return renamedAway.ReplaceAllString(strings.TrimPrefix(name, "/"), "")
}

// workloadOf is what c shares with the container that replaces it. A swarm task's
// name changes on every update, so it is its service; a pod's name changes with each
// Deployment rollout, so it is the workload at the top of its owner chain plus the
// container's name in the pod. Anything else is its name, without recreate suffixes.
func workloadOf(c Container) string {
	if service := c.Labels[SwarmServiceNameLabel]; service != "" {
		return "swarm:" + service
	}
	if kind := c.Labels["@k8s.workload.kind"]; kind != "" {
		inPod := c.ID[strings.LastIndex(c.ID, ":")+1:]
		return "k8s:" + c.Labels["@k8s.namespace"] + "/" + kind + "/" + c.Labels["@k8s.workload.name"] + "/" + inPod
	}
	return baseName(c.Name)
}

// RemovedFrom is the record of c, removed at at.
func RemovedFrom(c Container, at time.Time) RemovedContainer {
	r := RemovedContainer{
		ID:         c.ID,
		Name:       c.Name,
		Host:       c.Host,
		Image:      c.Image,
		OOMKilled:  c.OOMKilled,
		FinishedAt: c.FinishedAt,
		RemovedAt:  at.UTC(),
		Workload:   workloadOf(c),
	}
	if c.State == "exited" || c.State == "dead" {
		code := c.ExitCode
		r.ExitCode = &code
	}
	return r
}

// Add keeps r, newest last, dropping what is past a day old or over the host's cap.
func (rr *RemovedRecords) Add(r RemovedContainer) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	kept := slices.DeleteFunc(rr.byHost[r.Host], func(old RemovedContainer) bool { return old.ID == r.ID })
	kept = append(kept, r)
	rr.byHost[r.Host] = rr.trim(kept)
	rr.notify()
}

// Forget drops every record whose workload a running container on host now has
// again, so a redeploy does not leave its old container behind as a ghost. A swarm
// service or a Kubernetes workload spans nodes, so its records go from every host.
func (rr *RemovedRecords) Forget(host string, running map[string]bool) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	changed := false
	for h, records := range rr.byHost {
		kept := slices.DeleteFunc(slices.Clone(records), func(r RemovedContainer) bool {
			workload := r.Workload
			if workload == "" {
				workload = baseName(r.Name)
			}
			return (h == host || spansHosts(workload)) && running[workload]
		})
		if len(kept) != len(records) {
			rr.byHost[h] = kept
			changed = true
		}
	}
	if changed {
		rr.notify()
	}
}

// spansHosts is true for a workload whose successor may run on another node.
func spansHosts(workload string) bool {
	return strings.HasPrefix(workload, "swarm:") || strings.HasPrefix(workload, "k8s:")
}

// List is every record still within the day, newest first.
func (rr *RemovedRecords) List() []RemovedContainer {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	all := []RemovedContainer{}
	for host, records := range rr.byHost {
		records = rr.trim(records)
		rr.byHost[host] = records
		all = append(all, records...)
	}
	slices.SortStableFunc(all, func(a, b RemovedContainer) int { return b.RemovedAt.Compare(a.RemovedAt) })
	return all
}

// Subscribe signals ch on every change until ctx ends. Sends never block.
func (rr *RemovedRecords) Subscribe(ctx context.Context, ch chan<- struct{}) {
	rr.mu.Lock()
	rr.subs[ch] = struct{}{}
	rr.mu.Unlock()
	context.AfterFunc(ctx, func() {
		rr.mu.Lock()
		delete(rr.subs, ch)
		rr.mu.Unlock()
	})
}

func (rr *RemovedRecords) trim(records []RemovedContainer) []RemovedContainer {
	cutoff := rr.now().Add(-removedKeepFor)
	records = slices.DeleteFunc(records, func(r RemovedContainer) bool { return r.RemovedAt.Before(cutoff) })
	if len(records) > removedPerHost {
		records = slices.Clone(records[len(records)-removedPerHost:])
	}
	return records
}

func (rr *RemovedRecords) notify() {
	for ch := range rr.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// Follow keeps rr current from a host's events until ctx ends. A destroy carries the
// last state the store held (see Store.run). runningNames is the set of workloads running
// on a host as workloadOf gives them (every host for ""), or nil when it could not be listed.
func (rr *RemovedRecords) Follow(ctx context.Context, events <-chan ContainerEvent, runningNames func(host string) map[string]bool) {
	for {
		select {
		case <-ctx.Done():
			return
		case event := <-events:
			switch event.Name {
			case "destroy":
				if event.Container == nil {
					continue
				}
				// A recreate starts the successor before removing the old one, which is
				// then no ghost at all.
				workload, host := workloadOf(*event.Container), event.Host
				if spansHosts(workload) {
					host = ""
				}
				if running := runningNames(host); running[workload] {
					continue
				}
				c := *event.Container
				if c.Host == "" {
					c.Host = event.Host
				}
				rr.Add(RemovedFrom(c, rr.now()))
			case "start", "create", "update":
				// Kubernetes never sends a start: a pod that runs arrives as a create
				// or an update carrying it.
				if event.Name != "start" && (event.Container == nil || event.Container.State != "running") {
					continue
				}
				if running := runningNames(event.Host); running != nil {
					rr.Forget(event.Host, running)
				}
			}
		}
	}
}

// RunningNames is the set of workloads running in containers, as Follow compares them.
func RunningNames(containers []Container) map[string]bool {
	names := make(map[string]bool, len(containers))
	for _, c := range containers {
		if c.State == "running" {
			names[workloadOf(c)] = true
		}
	}
	return names
}
