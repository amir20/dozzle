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
	RemovedKeepFor  = 24 * time.Hour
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

// swarmTaskSuffix is the task id Dozzle Cloud drops from a swarm task's name, keeping
// its slot (shop_api.1.<25 chars> -> shop_api.1), as it stores every name.
var swarmTaskSuffix = regexp.MustCompile(`^(.+\..+)\.[a-z0-9]{25}$`)

// StoredName is the name Dozzle Cloud keeps a container's data under.
func StoredName(name string) string {
	return swarmTaskSuffix.ReplaceAllString(name, "$1")
}

// baseName is the name a container ran under before a recreate moved it aside.
func baseName(name string) string {
	return renamedAway.ReplaceAllString(strings.TrimPrefix(name, "/"), "")
}

// WorkloadOf is what c shares with the container that replaces it. A swarm task's
// name changes on every update, so it is its service; a pod's name changes with each
// Deployment rollout, so it is the workload at the top of its owner chain plus the
// container's name in the pod. Anything else is its name, without recreate suffixes.
func WorkloadOf(c Container) string {
	if service := c.Labels[SwarmServiceNameLabel]; service != "" {
		return "swarm:" + service
	}
	if kind := c.Labels["@k8s.workload.kind"]; kind != "" {
		inPod := c.ID[strings.LastIndex(c.ID, ":")+1:]
		return "k8s:" + c.Labels["@k8s.namespace"] + "/" + kind + "/" + c.Labels["@k8s.workload.name"] + "/" + inPod
	}
	return baseName(c.Name)
}

// Namespace is the sidebar group labels put a container in, as the UI's
// Container.namespace reads them. Empty for none.
func Namespace(labels map[string]string) string {
	for _, k := range []string{"dev.dozzle.group", "coolify.projectName", "com.docker.stack.namespace", "com.docker.compose.project"} {
		if v := labels[k]; v != "" {
			return v
		}
	}
	return ""
}

// RemovedFrom is the record of c, removed at at.
func RemovedFrom(c Container, at time.Time) RemovedContainer {
	r := RemovedContainer{
		ID:         c.ID,
		Name:       c.Name,
		Host:       c.Host,
		Image:      c.Image,
		Group:      Namespace(c.Labels),
		OOMKilled:  c.OOMKilled,
		Created:    c.Created,
		FinishedAt: c.FinishedAt,
		RemovedAt:  at.UTC(),
		Workload:   WorkloadOf(c),
	}
	if c.State == "exited" || c.State == "dead" || c.State == "restarting" {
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
	rr.setHost(r.Host, rr.trim(kept))
	rr.notify()
}

// FromCloud is the record of a container Dozzle Cloud holds logs for, with how it
// ended when a Dozzle pushed its removal (removedAt set). Without that, Cloud never
// saw it go, so its newest stored line stands in for when it went.
func FromCloud(id, name, host, image, group string, lastLog time.Time, exitCode *int, oomKilled bool, finishedAt, removedAt time.Time) RemovedContainer {
	r := RemovedContainer{
		ID: id, Name: name, Host: host, Image: image, Group: group, Workload: baseName(name),
		ExitCode: exitCode, OOMKilled: oomKilled, FinishedAt: finishedAt.UTC(), RemovedAt: removedAt.UTC(),
	}
	if removedAt.IsZero() {
		r.RemovedAt, r.FromCloud = lastLog.UTC(), true
	}
	if finishedAt.IsZero() {
		r.FinishedAt = r.RemovedAt
	}
	return r
}

// Seed adds what Dozzle Cloud listed (see cloud.seedRemoved), so containers removed
// before a restart are listed again. It skips what is still here (live, by id) and
// what rr holds already, and marks Replaced what a running container of the same
// workload on its host took over.
func (rr *RemovedRecords) Seed(records []RemovedContainer, live []Container) {
	present, running := liveWorkloads(live)

	rr.mu.Lock()
	defer rr.mu.Unlock()
	changed := false
	for _, r := range records {
		held := rr.byHost[r.Host]
		// shortcut: a pod's record can't be matched to its Deployment (Cloud keeps only the pod name), so k8s records aren't seeded; send the workload key if k8s needs them.
		if strings.Contains(r.Workload, "/") || present[r.ID] ||
			slices.ContainsFunc(held, func(old RemovedContainer) bool { return old.ID == r.ID }) {
			continue
		}
		r.Replaced = running[r.Host][r.Workload]
		held = append(held, r)
		slices.SortStableFunc(held, func(a, b RemovedContainer) int { return a.RemovedAt.Compare(b.RemovedAt) })
		rr.setHost(r.Host, rr.trim(held))
		changed = true
	}
	if changed {
		rr.notify()
	}
}

// liveWorkloads is the ids in live, and per host the workloads a running container
// there has, as a record read back from Cloud names them.
func liveWorkloads(live []Container) (present map[string]bool, running map[string]map[string]bool) {
	present, running = make(map[string]bool, len(live)), map[string]map[string]bool{}
	for _, c := range live {
		present[c.ID] = true
		if c.State == "running" {
			if running[c.Host] == nil {
				running[c.Host] = map[string]bool{}
			}
			running[c.Host][WorkloadOf(c)] = true
			// Cloud names a swarm task by its slot, so a newer task in that slot replaces it.
			running[c.Host][baseName(StoredName(c.Name))] = true
		}
	}
	return present, running
}

// History is records Cloud listed, as Seed would keep them: what is still in live
// is dropped, and what a running container of the same workload took over is
// marked Replaced. A pod's record is dropped too (see Seed).
func History(records []RemovedContainer, live []Container) []RemovedContainer {
	present, running := liveWorkloads(live)
	out := make([]RemovedContainer, 0, len(records))
	for _, r := range records {
		if strings.Contains(r.Workload, "/") || present[r.ID] {
			continue
		}
		r.Replaced = running[r.Host][r.Workload]
		out = append(out, r)
	}
	return out
}

// Forget marks Replaced every record whose workload a running container on host now
// has again, so a redeploy does not leave its old container in the sidebar as a ghost.
// A swarm service or a Kubernetes workload spans nodes, so it reaches every host.
func (rr *RemovedRecords) Forget(host string, running map[string]bool) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	changed := false
	for h, records := range rr.byHost {
		for i, r := range records {
			workload := r.Workload
			if workload == "" {
				workload = baseName(r.Name)
			}
			if !r.Replaced && (h == host || spansHosts(workload)) && running[workload] {
				records[i].Replaced = true
				changed = true
			}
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
		rr.setHost(host, records)
		all = append(all, records...)
	}
	slices.SortStableFunc(all, func(a, b RemovedContainer) int { return b.RemovedAt.Compare(a.RemovedAt) })
	return all
}

// Find is the record of the container id removed from host, if it is still within the day.
func (rr *RemovedRecords) Find(host, id string) (RemovedContainer, bool) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	existing, ok := rr.byHost[host]
	if !ok {
		return RemovedContainer{}, false
	}
	records := rr.trim(existing)
	rr.setHost(host, records)
	i := slices.IndexFunc(records, func(r RemovedContainer) bool { return r.ID == id })
	if i < 0 {
		return RemovedContainer{}, false
	}
	return records[i], true
}

func (rr *RemovedRecords) setHost(host string, records []RemovedContainer) {
	if len(records) == 0 {
		delete(rr.byHost, host)
		return
	}
	rr.byHost[host] = records
}

// RunName is the name it ran under, before a recreate moved it aside to remove it.
func (r RemovedContainer) RunName() string {
	return baseName(r.Name)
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
	cutoff := rr.now().Add(-RemovedKeepFor)
	records = slices.DeleteFunc(records, func(r RemovedContainer) bool { return r.RemovedAt.Before(cutoff) })
	// Replaced and removed records each keep their newest removedPerHost, so
	// redeploys never push out a container that was really removed.
	kept, n := []RemovedContainer{}, map[bool]int{}
	for _, r := range slices.Backward(records) {
		if n[r.Replaced] < removedPerHost {
			n[r.Replaced]++
			kept = append(kept, r)
		}
	}
	slices.Reverse(kept)
	return kept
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
// on a host as WorkloadOf gives them (every host for ""), or nil when it could not be listed.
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
				// then replaced from the start.
				workload, host := WorkloadOf(*event.Container), event.Host
				if spansHosts(workload) {
					host = ""
				}
				c := *event.Container
				if c.Host == "" {
					c.Host = event.Host
				}
				r := RemovedFrom(c, rr.now())
				r.Replaced = runningNames(host)[workload]
				rr.Add(r)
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
			names[WorkloadOf(c)] = true
		}
	}
	return names
}
