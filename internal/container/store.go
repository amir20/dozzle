package container

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/puzpuzpuz/xsync/v4"
	"github.com/rs/zerolog/log"
	"golang.org/x/sync/singleflight"
)

type StatsCollector interface {
	Start(parentCtx context.Context) bool
	Subscribe(ctx context.Context, stats chan<- ContainerStat)
	Stop()
}

// Store is one host's containers, kept current from the engine's event
// stream, plus the fan-out of those events to subscribers.
//
// Three things write to the map, and the rules between them are the whole design:
//
//   - the event loop (store_events.go) applies events in order on one
//     goroutine. What it writes is the newest truth there is.
//   - a refresh (store_refresh.go) lists everything after the stream
//     (re)connects, because the engine does not replay what was sent while nobody
//     listened. It yields to anything the loop changed while the list was in flight,
//     and replays to the loop whatever it found that the stream never said.
//   - FindContainer inspects a container that is only known from a list, outside any
//     lock, and merges the result the same way.
//
// Entries are immutable: every change stores a new *Container (see patch), which is
// what lets a refresh or an inspect tell whether the loop got there first.
//
// store_fanout.go is delivery: bounded sends, so one stalled subscriber
// costs its own messages and never the loop.
type Store struct {
	containers     *xsync.Map[string, *Container]
	client         Client
	labels         ContainerLabels
	statsCollector StatsCollector
	volumeMonitor  *volumeMonitor
	sizeMonitor    *sizeMonitor
	// reclaimable is the host's, as of the last volume walk; nil before it.
	reclaimable atomic.Pointer[Reclaimable]
	ctx         context.Context
	timing      storeTiming

	// the event loop
	events chan ContainerEvent
	// ready is closed once boot's first refresh has run, so callers can stop waiting
	// on it when their own context ends.
	ready chan struct{}
	// announced is the StartedAt each container was last announced to new-container
	// subscribers with. Only the event loop touches it.
	announced map[string]time.Time
	// checks cancels the pending look at each container that waits to be started: again
	// (checkRestart), or for the first time (checkCreated). Only the event loop touches it.
	checks map[string]context.CancelFunc
	// unstarted is how checkCreated hands a container to the event loop.
	unstarted chan string

	// subscribers
	subscribers             *xsync.Map[context.Context, *eventSubscriber]
	newContainerSubscribers *xsync.Map[context.Context, chan<- Container]

	// refreshing
	//
	// staleGen is bumped every time the event stream reconnects, and freshGen records
	// the staleGen the last successful list covered. They differ while the map may be
	// missing whatever happened while no stream was running, including when the very
	// first list failed. A generation rather than a flag, so a reconnect that lands
	// while a refresh is in flight is not cleared by that refresh finishing.
	staleGen atomic.Uint64
	freshGen atomic.Uint64
	// refreshes runs one refresh at a time on its own goroutine and lets every caller
	// that needs it wait on the same one. A caller whose context ends stops waiting,
	// and the refresh carries on for the others.
	refreshes singleflight.Group
	// refreshWake wakes the one refresher goroutine. Every reconnect used to start its
	// own retry loop, and they piled up for as long as the daemon stayed down.
	refreshWake chan struct{}
	// inspects merges concurrent inspects of one container into one, whoever asked:
	// a request, the event loop adding a container, or a refresh filling in a list
	// entry. Each of them merges the result its own way, so only the call is shared.
	inspects singleflight.Group
	// filterLists merges the lists that lookups made at the same time check a user's labels against.
	filterLists singleflight.Group
}

const defaultTimeout = 10 * time.Second

func NewStore(ctx context.Context, client Client, statsCollect StatsCollector, labels ContainerLabels) *Store {
	return newStore(ctx, client, statsCollect, labels, defaultStoreTiming)
}

func newStore(ctx context.Context, client Client, statsCollect StatsCollector, labels ContainerLabels, timing storeTiming) *Store {
	log.Debug().Str("host", client.Host().Name).Interface("labels", labels).Msg("initializing container store")

	s := &Store{
		containers:              xsync.NewMap[string, *Container](),
		client:                  client,
		subscribers:             xsync.NewMap[context.Context, *eventSubscriber](),
		newContainerSubscribers: xsync.NewMap[context.Context, chan<- Container](),
		statsCollector:          statsCollect,
		ready:                   make(chan struct{}),
		refreshWake:             make(chan struct{}, 1),
		timing:                  timing,
		events:                  make(chan ContainerEvent),
		ctx:                     ctx,
		labels:                  labels,
		checks:                  make(map[string]context.CancelFunc),
		unstarted:               make(chan string),
	}
	s.volumeMonitor = newVolumeMonitor(s)
	s.volumeMonitor.start(ctx)
	s.sizeMonitor = newSizeMonitor(s, client)
	s.sizeMonitor.start(ctx)

	go s.run()

	return s
}

// applyMountStats updates a container's MountStats and broadcasts an "update"
// event so subscribers (SSE) can propagate the new data to clients.
func (s *Store) applyMountStats(id string, stats map[string]MountStat) {
	updated, ok := s.patch(id, func(c *Container) bool {
		c.MountStats = stats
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

// applySize records a container's writable-layer size and broadcasts an "update"
// when it changed, the same way applyMountStats does.
func (s *Store) applySize(id string, size int64) {
	updated, ok := s.patch(id, func(c *Container) bool {
		if c.SizeRw != nil && *c.SizeRw == size {
			return false
		}
		c.SizeRw = &size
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

// Reclaimable is what the host could free as of the last volume walk, or nil when
// none has run (or the client cannot measure).
func (s *Store) Reclaimable() *Reclaimable {
	return s.reclaimable.Load()
}

// Prune deletes what opts picks and measures the host again right away, so
// Reclaimable shows what is left without waiting out volumeRefreshInterval.
func (s *Store) Prune(ctx context.Context, opts PruneOptions) (PruneResult, error) {
	pruner, ok := s.client.(Pruner)
	if !ok {
		return PruneResult{}, errors.ErrUnsupported
	}
	result, err := pruner.Prune(ctx, opts)
	// even after an error: a prune that failed halfway still deleted something
	s.sizeMonitor.remeasure(ctx, opts.Containers)
	return result, err
}

// applyVolumes records the volumes a container mounts and broadcasts an "update"
// when they changed.
func (s *Store) applyVolumes(id string, volumes []VolumeUsage) {
	updated, ok := s.patch(id, func(c *Container) bool {
		if slices.Equal(c.Volumes, volumes) {
			return false
		}
		c.Volumes = volumes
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

var (
	ErrContainerNotFound = errors.New("container not found")
	maxFetchParallelism  = int64(30)
)

// waitReady blocks until init's first refresh has run, or ctx ends.
func (s *Store) waitReady(ctx context.Context) error {
	select {
	case <-s.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// userFilterIDs lists the containers a user's labels allow. It is bounded by
// defaultTimeout: on bare s.ctx a hung daemon hung the request forever.
func (s *Store) userFilterIDs(ctx context.Context, labels ContainerLabels) (map[string]Container, error) {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	validContainers, err := s.client.ListContainers(ctx, labels)
	if err != nil {
		return nil, err
	}
	if len(validContainers) == 0 {
		log.Warn().Interface("userLabels", labels).Msg("no containers found with user labels")
	}
	byID := make(map[string]Container, len(validContainers))
	for _, c := range validContainers {
		byID[c.ID] = c
	}
	return byID, nil
}

// userMaySee tells whether a user's labels allow a container. A merged log looks up all of its
// containers at once, so they share one list.
func (s *Store) userMaySee(ctx context.Context, id string, labels ContainerLabels) (bool, error) {
	// fmt prints maps in key order.
	result := s.filterLists.DoChan(fmt.Sprintf("%q", labels), func() (any, error) {
		return s.userFilterIDs(s.ctx, labels)
	})
	select {
	case r := <-result:
		if r.Err != nil {
			return false, r.Err
		}
		if _, ok := r.Val.(map[string]Container)[id]; ok || !r.Shared {
			return ok, nil
		}
	case <-ctx.Done():
		return false, ctx.Err()
	}
	// The shared list can be from just before this container started.
	validIDMap, err := s.userFilterIDs(ctx, labels)
	_, ok := validIDMap[id]
	return ok, err
}

func (s *Store) ListContainers(ctx context.Context, labels ContainerLabels) ([]Container, error) {
	if err := s.waitReady(ctx); err != nil {
		return nil, err
	}

	if err := s.ensureFresh(ctx); err != nil {
		return nil, err
	}

	containers := make([]Container, 0)
	if labels.Exists() {
		validIDMap, err := s.userFilterIDs(ctx, labels)
		if err != nil {
			return nil, err
		}

		s.containers.Range(func(_ string, c *Container) bool {
			if _, ok := validIDMap[c.ID]; ok {
				containers = append(containers, *c)
			}
			return true
		})
	} else {
		s.containers.Range(func(_ string, c *Container) bool {
			containers = append(containers, *c)
			return true
		})
	}

	return containers, nil
}

func (s *Store) FindContainer(ctx context.Context, id string, labels ContainerLabels) (Container, error) {
	if err := s.waitReady(ctx); err != nil {
		return Container{}, err
	}
	if labels.Exists() {
		allowed, err := s.userMaySee(ctx, id, labels)
		if err != nil {
			return Container{}, err
		}

		if !allowed {
			log.Warn().Str("id", id).Msg("user doesn't have access to container")
			return Container{}, ErrContainerNotFound
		}
	}

	if c, ok := s.containers.Load(id); !ok {
		log.Debug().Str("id", id).Msg("container not found")
		return Container{}, ErrContainerNotFound
	} else if c.FullyLoaded {
		return *c, nil
	}

	return s.loadFully(ctx, id)
}

// inspect fetches a container from the engine, merging concurrent inspects of the
// same id into one call however many callers want it. The fetch runs on the store's
// context so a caller that goes away neither fails it for the others nor logs an
// error; ctx only bounds how long this caller waits for it.
func (s *Store) inspect(ctx context.Context, id string) (Container, error) {
	result := s.inspects.DoChan(id, func() (any, error) {
		fetchCtx, cancel := context.WithTimeout(s.ctx, defaultTimeout)
		defer cancel()
		return s.client.FindContainer(fetchCtx, id)
	})
	select {
	case r := <-result:
		if r.Err != nil {
			return Container{}, r.Err
		}
		return r.Val.(Container), nil
	case <-ctx.Done():
		return Container{}, ctx.Err()
	}
}

// loadFully inspects a container that is only known from a list and stores the result.
//
// The inspect can take up to defaultTimeout, so it runs outside any lock. Inside
// Compute it held the bucket lock for that long and stalled the event loop behind it
// whenever the loop touched a container in the same bucket.
func (s *Store) loadFully(ctx context.Context, id string) (Container, error) {
	prev, ok := s.containers.Load(id)
	if !ok {
		return Container{}, ErrContainerNotFound
	}
	if prev.FullyLoaded {
		return *prev, nil
	}

	log.Debug().Str("id", id).Msg("container is not fully loaded, fetching it")
	fetched, err := s.inspect(ctx, id)
	if err != nil {
		if ctx.Err() != nil {
			// this caller gave up; the inspect carries on for whoever else wants it
			return Container{}, err
		}
		log.Error().Err(err).Str("id", id).Msg("failed to fetch container")
		return *prev, nil
	}

	container, found, updated := s.mergeFetched(prev, fetched)
	if !found {
		log.Warn().Str("id", id).Msg("container was removed while fetching it")
		return Container{}, ErrContainerNotFound
	}

	if updated {
		go func() {
			// read back at send time: the event loop may have changed the entry since
			latest, ok := s.containers.Load(id)
			if !ok {
				return
			}
			s.broadcast(ContainerEvent{
				Name:      "update",
				Host:      latest.Host,
				ActorID:   id,
				Time:      time.Now(),
				Container: latest,
			})
		}()
	}

	return *container, nil
}

func (s *Store) Client() Client {
	return s.client
}

// startStats starts the stats collector in the background. Start blocks for the
// collector's whole life and returns true once the collector this call started has
// stopped; the history then has a gap in it, so it is cleared.
func (s *Store) startStats() {
	go func() {
		if s.statsCollector.Start(s.ctx) {
			s.containers.Range(func(_ string, c *Container) bool {
				if c.Stats != nil {
					c.Stats.Clear()
				}
				return true
			})
		}
	}()
}

func (s *Store) SubscribeEvents(ctx context.Context, events chan<- ContainerEvent) {
	stats := StatsWanted(ctx)
	if stats {
		s.startStats()
	}

	s.subscribers.Store(ctx, &eventSubscriber{ch: events, name: subscriberNameFrom(ctx)})
	go func() {
		<-ctx.Done()
		s.subscribers.Delete(ctx)
		if stats {
			s.statsCollector.Stop()
		}
	}()
}

func (s *Store) SubscribeStats(ctx context.Context, stats chan<- ContainerStat) {
	s.startStats()

	s.statsCollector.Subscribe(ctx, stats)
	go func() {
		<-ctx.Done()
		s.statsCollector.Stop()
	}()
}

func (s *Store) SubscribeNewContainers(ctx context.Context, containers chan<- Container) {
	s.newContainerSubscribers.Store(ctx, containers)
	go func() {
		<-ctx.Done()
		s.newContainerSubscribers.Delete(ctx)
	}()
}
