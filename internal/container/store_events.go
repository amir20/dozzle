package container

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/puzpuzpuz/xsync/v4"
	"github.com/rs/zerolog/log"
)

// MatchesLabels reports whether labels hold an allowed value for every filter key.
// The store uses it as a cheap pre-check, so an update for a container outside its
// filter does not cost a full list every time it changes.
func MatchesLabels(labels map[string]string, filter ContainerLabels) bool {
	for key, values := range filter {
		value, ok := labels[key]
		if !ok || !slices.Contains(values, value) {
			return false
		}
	}
	return true
}

// MatchesLabelFilter reports whether labels pass the label= entries of filter the
// way the daemon reads them: "key" asks for the label, "key=value" for that value,
// several values of one key are alternatives, and different keys must all match.
// Keys other than label are not checked.
func MatchesLabelFilter(labels map[string]string, filter ContainerLabels) bool {
	values := make(map[string][]string)
	for _, entry := range filter["label"] {
		key, value, hasValue := strings.Cut(entry, "=")
		if _, ok := values[key]; !ok {
			values[key] = nil
		}
		if hasValue {
			values[key] = append(values[key], value)
		}
	}
	for key, allowed := range values {
		value, ok := labels[key]
		if !ok || len(allowed) > 0 && !slices.Contains(allowed, value) {
			return false
		}
	}
	return true
}

// addContainer records a newly created or started container and returns what it
// stored. It does not notify: create and start both land here for the same container,
// so the caller decides which of them counts as the container starting.
//
// With no filter configured the inspect alone is enough. With one, the list is the
// authoritative membership check: filter keys can be docker filters that are not
// labels at all, so MatchesLabels cannot stand in for it. It runs first, so a
// container outside the filter never costs an inspect.
//
// FindContainer can fail transiently (the daemon is busy right after a compose recreate,
// or the inspect times out). Nothing re-adds the container afterwards, so it would stay
// missing from the store until the next reconnect and the UI would never update it again.
// Fall back to the list entry in that case: it is not FullyLoaded, so the next
// FindContainer fills in the rest.
func (s *Store) addContainer(id string, timeout time.Duration) (Container, bool) {
	var listed *Container
	if s.labels.Exists() {
		if listed = s.listedEntry(id, timeout); listed == nil {
			return Container{}, false
		}
	}

	// Each call gets its own time: a slow inspect used to leave none for the fallback.
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	found, err := s.inspect(ctx, id)
	if err == nil {
		return *s.storeKeepingStats(found), true
	}

	log.Warn().Err(err).Str("id", id).Msg("failed to inspect container, falling back to list entry")
	if listed == nil {
		if listed = s.listedEntry(id, timeout); listed == nil {
			return Container{}, false
		}
	}
	return *s.storeKeepingStats(*listed), true
}

// addFromEvent stores the container an event is about. A k8s event carries it whole;
// asking for it again costs a request each, or a full pod list with a filter set.
func (s *Store) addFromEvent(event ContainerEvent) (Container, bool) {
	if event.Container == nil || !event.Container.FullyLoaded {
		return s.addContainer(event.ActorID, 3*time.Second)
	}
	if !MatchesLabels(event.Container.Labels, s.labels) {
		return Container{}, false
	}
	return *s.storeKeepingStats(*event.Container), true
}

// listedEntry is the store's filtered list entry for id, or nil if the list does not
// have it. A list that fails cannot say, and no other event will bring the container, so
// the refresher is left to find it.
func (s *Store) listedEntry(id string, timeout time.Duration) *Container {
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	list, err := s.client.ListContainers(ctx, s.labels)
	if err != nil {
		log.Warn().Err(err).Str("id", id).Msg("failed to list containers while adding container")
		s.markStale()
		return nil
	}
	if i := slices.IndexFunc(list, func(item Container) bool { return item.ID == id }); i >= 0 {
		listed := list[i]
		return &listed
	}
	return nil
}

// patch applies change to a copy of a container and stores the copy. Entries are
// never mutated in place: readers hold the old pointer, and a refresh compares
// against it. change returns false to leave the entry alone. ok is false when the
// container is unknown or was left alone.
func (s *Store) patch(id string, change func(c *Container) bool) (patched *Container, ok bool) {
	patched, _ = s.containers.Compute(id, func(c *Container, loaded bool) (*Container, xsync.ComputeOp) {
		if !loaded {
			return c, xsync.CancelOp
		}
		copy := *c
		if !change(&copy) {
			return c, xsync.CancelOp
		}
		ok = true
		return &copy, xsync.UpdateOp
	})
	return patched, ok
}

// run is the store's one goroutine: it boots the store, then applies events and stats
// for as long as the store lives. Everything that changes a container because of an
// event happens here, in order.
func (s *Store) run() {
	// Room for what comes in while the loop waits on an inspect, or the history gets gaps.
	stats := make(chan ContainerStat, 1024)
	s.statsCollector.Subscribe(s.ctx, stats)

	s.boot()

	for {
		select {
		case event := <-s.events:
			log.Trace().Str("event", event.Name).Str("id", event.ActorID).Msg("received container event")
			// The engine's destroy names nothing but the id, and the container is gone
			// from the map once handled, so it carries the last state the store held
			// for whoever remembers removed containers (RemovedRecords.Follow) or
			// alerts on them. A k8s destroy brings its own, also for a pod the filter
			// hides, so one the store never held goes without.
			if event.Name == "destroy" && !event.replayed {
				// Taken out in one step, so a refresh can't announce the removal too.
				c, known := s.containers.LoadAndDelete(event.ActorID)
				if !known {
					event.Container = nil
				} else if event.Container == nil {
					last := *c
					event.Container = &last
				}
			}
			s.handleEvent(event)
			s.broadcast(event)

		case id := <-s.unstarted:
			cancel, ok := s.checks[id]
			if !ok {
				continue // started or removed just as it was handed over
			}
			cancel()
			delete(s.checks, id)
			if added, ok := s.addContainer(id, 3*time.Second); ok && added.State == "running" {
				s.notifyNewContainer(added)
			}

		case stat := <-stats:
			if container, ok := s.containers.Load(stat.ID); ok && container.Stats != nil {
				s.volumeMonitor.observe(container, stat)
				s.sizeMonitor.observe(container, stat)
				stat.ID = ""
				container.Stats.Push(stat)
			}
		case <-s.ctx.Done():
			return
		}
	}
}

// boot connects the event stream, fills the map and opens the store to callers.
func (s *Store) boot() {
	go s.refresher()

	// the stream starts before the first list, so what happens during the list is not
	// missed once the subscription is live
	s.staleGen.Add(1)
	go s.streamEvents()
	if err := s.ensureFresh(s.ctx); err != nil {
		// ready is not held back on it: callers get the error from their own
		// ListContainers instead of hanging while the daemon is down
		log.Error().Err(err).Str("host", s.client.Host().Name).Msg("failed to list containers while initializing container store, retrying")
		s.wakeRefresher()
	}

	// The subscription goes live a moment after streamEvents starts, and a container
	// that starts in between is in neither the list nor the stream. Holding the first
	// list back would add that wait to every boot, so look again afterwards instead:
	// one list, no inspects.
	go func() {
		if !SleepOrDone(s.ctx, s.timing.subscribeGrace) || s.staleGen.Load() != s.freshGen.Load() {
			return
		}
		if missed, err := s.refresh(false); err == nil {
			s.replay(missed)
		}
	}()

	close(s.ready)
}

func (s *Store) handleEvent(event ContainerEvent) {
	id := event.ActorID
	switch event.Name {
	case "create", "start", "die", "stop", "destroy":
		if cancel, ok := s.checks[id]; ok {
			cancel()
			delete(s.checks, id)
		}
	}

	switch event.Name {
	case "create":
		if event.Container == nil {
			// Docker follows a create with a start, which inspects the container anyway.
			// Doing both held this loop up twice for each container of a big compose up.
			ctx, cancel := context.WithCancel(s.ctx)
			s.checks[id] = cancel
			go s.checkCreated(ctx, id)
			return
		}
		// A pod created running would otherwise never be announced.
		if added, ok := s.addFromEvent(event); ok && added.State == "running" {
			s.notifyNewContainer(added)
		}

	case "start":
		if added, ok := s.addContainer(id, defaultTimeout); ok {
			s.notifyNewContainer(added)
		}

	case "destroy":
		log.Debug().Str("id", id).Msg("container destroyed")
		s.containers.Delete(id)
		delete(s.announced, id)
		s.sizeMonitor.forget(id)
		s.volumeMonitor.forget(id)

	case "update":
		s.handleUpdate(event)

	case "die":
		log.Debug().Str("id", id).Msg("container died")
		// Docker says so on the die when it starts the container again by itself.
		restarting := event.ActorAttributes["restarting"] == "true"
		died, known := s.patch(id, func(c *Container) bool {
			c.State = "exited"
			if restarting {
				c.State = "restarting"
			}
			c.FinishedAt = time.Now()
			// A healthcheck only runs while the container does.
			c.Health = ""
			// Docker puts the exit code on the die event; a start re-inspects,
			// which is where RestartCount and OOMKilled are refreshed.
			if code, err := strconv.Atoi(event.ActorAttributes["exitCode"]); err == nil {
				c.ExitCode = code
			}
			return true
		})
		if known && restarting {
			ctx, cancel := context.WithCancel(s.ctx)
			s.checks[id] = cancel
			go s.checkRestart(ctx, died)
		}
		s.sizeMonitor.died(id)

	case "stop":
		// Stopped while it waited to be started again: no other die follows.
		s.patch(id, func(c *Container) bool {
			if c.State != "restarting" {
				return false
			}
			c.State = "exited"
			return true
		})

	case "oom":
		// Sent just before the die of a run the kernel killed for memory.
		s.patch(id, func(c *Container) bool {
			c.OOMKilled = true
			return true
		})

	case "pause", "unpause":
		state := "paused"
		if event.Name == "unpause" {
			state = "running"
		}
		log.Debug().Str("id", id).Str("state", state).Msg("container state changed")
		s.patch(id, func(c *Container) bool {
			c.State = state
			return true
		})

	case "health_status: healthy", "health_status: unhealthy":
		_, health, _ := strings.Cut(event.Name, ": ")
		log.Debug().Str("id", id).Str("health", health).Msg("container health status changed")
		s.patch(id, func(c *Container) bool {
			c.Health = health
			return true
		})

	case "rename":
		s.patch(id, func(c *Container) bool {
			// A dev.dozzle.name or coolify.serviceName label pins a custom
			// display name (see newContainer). That name must survive a
			// docker-level rename, so only follow the rename when the name
			// actually comes from Docker.
			if c.Labels["dev.dozzle.name"] != "" || c.Labels["coolify.serviceName"] != "" {
				log.Debug().Str("id", id).Msg("ignoring rename: container has a custom name label")
				return false
			}
			log.Debug().Str("id", id).Str("name", event.ActorAttributes["name"]).Msg("container renamed")
			c.Name = event.ActorAttributes["name"]
			return true
		})
	}
}

// checkCreated has the loop add a container that was created but not started soon after.
func (s *Store) checkCreated(ctx context.Context, id string) {
	if !SleepOrDone(ctx, s.timing.subscribeGrace) {
		return
	}
	select {
	case s.unstarted <- id:
	case <-ctx.Done():
	}
}

// checkRestart looks once at a container that should have been started again by now.
// When that start fails, on a port that was taken meanwhile for example, Docker gives
// up without an event, and the container would read as restarting for good.
func (s *Store) checkRestart(ctx context.Context, died *Container) {
	if !SleepOrDone(ctx, s.timing.restartCheck) {
		return
	}
	found, err := s.inspect(ctx, died.ID)
	if err != nil {
		log.Warn().Err(err).Str("id", died.ID).Msg("failed to inspect container that should have restarted")
		return
	}
	if found.State != "exited" {
		return
	}

	updated, ok := s.patch(died.ID, func(c *Container) bool {
		if c.State != "restarting" || !c.FinishedAt.Equal(died.FinishedAt) {
			return false
		}
		c.State = "exited"
		return true
	})
	if !ok {
		return
	}

	// Not a stop: nobody stopped it, and alerts can ask for that event.
	s.broadcast(ContainerEvent{
		Name:      "update",
		Host:      updated.Host,
		ActorID:   updated.ID,
		Time:      time.Now(),
		Container: updated,
	})
}

// refreshSettings re-reads what `docker update` can change on a container and broadcasts
// an "update" when it did, the same way applySize does.
func (s *Store) refreshSettings(id string) {
	if _, known := s.containers.Load(id); !known {
		return
	}
	found, err := s.inspect(s.ctx, id)
	if err != nil {
		log.Warn().Err(err).Str("id", id).Msg("failed to inspect updated container")
		return
	}

	updated, ok := s.patch(id, func(c *Container) bool {
		if c.MemoryLimit == found.MemoryLimit && c.CPULimit == found.CPULimit && c.RestartPolicy == found.RestartPolicy {
			return false
		}
		c.MemoryLimit = found.MemoryLimit
		c.CPULimit = found.CPULimit
		c.RestartPolicy = found.RestartPolicy
		return true
	})
	if !ok {
		return
	}

	s.broadcast(ContainerEvent{
		Name:      "update",
		Host:      updated.Host,
		ActorID:   updated.ID,
		Time:      time.Now(),
		Container: updated,
	})
}

// handleUpdate applies an update that carries the container's new state. Only
// Kubernetes sends these. Docker sends one without a container for `docker update`.
func (s *Store) handleUpdate(event ContainerEvent) {
	update := event.Container
	if update == nil {
		s.refreshSettings(event.ActorID)
		return
	}

	started, died, diedUnseen := false, false, false
	updated, known := s.patch(event.ActorID, func(c *Container) bool {
		// A k8s pod can leave Pending without ever reporting Running: a short
		// Job goes straight to Succeeded, and a pod that crashes on boot
		// straight to CrashLoopBackOff. Either way it ran, so it counts as a
		// start, or neither the UI nor alerts learn it exists.
		leftCreated := c.State == "created" && (update.State == "exited" || update.State == "restarting")
		// A restart in place can be reported running to running, or crash to crash.
		// A created container carries the pod's start time, so it is no run to compare.
		restarted := c.State != "created" && !c.StartedAt.IsZero() && update.StartedAt.After(c.StartedAt)
		started = restarted || c.State != "running" && (update.State == "running" || leftCreated)
		// Kubernetes has no die event. One crash can go exited then restarting, and both
		// carry the same finish time, so each run dies once.
		died = (update.State == "exited" || update.State == "restarting") &&
			!update.FinishedAt.IsZero() && !update.FinishedAt.Equal(c.FinishedAt)
		// Seen running to running, the old run's end comes with the new one.
		diedUnseen = restarted && c.State == "running" && update.State == "running"
		c.Name = update.Name
		// Name and group both come from dev.dozzle.* on the pod, which can change in place.
		c.Group = update.Group
		// A pod created while Pending has no imageID yet, and a restart can pull a
		// new digest, so only the update knows what the container runs now.
		c.ImageDigest = update.ImageDigest
		c.State = update.State
		c.Labels = update.Labels
		c.StartedAt = update.StartedAt
		c.FinishedAt = update.FinishedAt
		c.RestartCount = update.RestartCount
		c.ExitCode = update.ExitCode
		c.OOMKilled = update.OOMKilled
		c.Created = update.Created
		c.Host = update.Host
		// A pod can be resized in place.
		c.MemoryLimit = update.MemoryLimit
		c.CPULimit = update.CPULimit
		return true
	})

	if !known {
		// The store never loaded this container: its create landed before the store's
		// first list, or adding it failed. A k8s watch no longer ends and forces a
		// fresh list, so pick it up here or it stays missing for the life of the process.
		if added, ok := s.addFromEvent(event); ok {
			updated, started = &added, true
		}
	}

	// Broadcast only: handling a die here would overwrite the state the update set.
	broadcastDie := func() {
		if updated.OOMKilled {
			s.broadcast(ContainerEvent{Name: "oom", ActorID: updated.ID, Host: updated.Host, Time: time.Now()})
		}
		s.broadcast(ContainerEvent{
			Name:            "die",
			ActorID:         updated.ID,
			Host:            updated.Host,
			Time:            time.Now(),
			ActorAttributes: map[string]string{"exitCode": strconv.Itoa(updated.ExitCode)},
		})
	}
	if diedUnseen {
		broadcastDie()
	}

	if started {
		// k8s sends create for a pending pod and only this update once it runs, so
		// this is where its start is announced
		s.broadcast(ContainerEvent{Name: "start", ActorID: updated.ID, Host: updated.Host, Time: time.Now()})
		s.notifyNewContainer(*updated)
	}

	if died {
		broadcastDie()
	}
}
