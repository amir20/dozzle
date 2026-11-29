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

// Forget drops every record on host whose name a running container now has again, so
// a redeploy does not leave its old container behind as a ghost.
func (rr *RemovedRecords) Forget(host string, running map[string]bool) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	records := rr.byHost[host]
	kept := slices.DeleteFunc(slices.Clone(records), func(r RemovedContainer) bool { return running[baseName(r.Name)] })
	if len(kept) != len(records) {
		rr.byHost[host] = kept
		rr.notify()
	}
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
// last state the store held (see Store.run). runningNames is the set of names running
// on a host, without the recreate suffixes, or nil when the host could not be listed.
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
				if running := runningNames(event.Host); running[baseName(event.Container.Name)] {
					continue
				}
				c := *event.Container
				if c.Host == "" {
					c.Host = event.Host
				}
				rr.Add(RemovedFrom(c, rr.now()))
			case "start":
				if running := runningNames(event.Host); running != nil {
					rr.Forget(event.Host, running)
				}
			}
		}
	}
}

// RunningNames is the set of names running in containers, as Follow compares them.
func RunningNames(containers []Container) map[string]bool {
	names := make(map[string]bool, len(containers))
	for _, c := range containers {
		if c.State == "running" {
			names[baseName(c.Name)] = true
		}
	}
	return names
}
