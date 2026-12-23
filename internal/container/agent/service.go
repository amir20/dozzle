package agent

import (
	"context"
	"io"
	"sync"
	"sync/atomic"

	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/imagecheck"
	"github.com/amir20/dozzle/types"
	"github.com/rs/zerolog/log"
)

type service struct {
	client   *Client
	host     atomic.Pointer[container.Host]
	retryMin time.Duration
	retryMax time.Duration

	// The last config the hub pushed, replayed when the agent reconnects: an
	// agent recreated without a persistent /data comes back with none.
	configMu     sync.Mutex
	notif        *notificationConfig
	cloud        *types.CloudConfig
	cloudVersion *int64
	cloudSet     bool
	// Set when any stream drops, claimed by the first events stream to reopen,
	// so one reconnect resends once however many tabs are subscribed.
	needsResync atomic.Bool
}

type notificationConfig struct {
	subscriptions []types.SubscriptionConfig
	dispatchers   []types.DispatcherConfig
	version       *int64
	seen          map[string]int64
}

func NewService(client *Client) ClientService {
	return &service{
		client:   client,
		retryMin: 1 * time.Second,
		retryMax: 30 * time.Second,
	}
}

func (a *service) FindContainer(ctx context.Context, id string, labels container.ContainerLabels) (container.Container, error) {
	return a.client.FindContainer(ctx, id, labels)
}

func (a *service) RawLogs(ctx context.Context, container container.Container, from time.Time, to time.Time, stdTypes container.StdType) (io.ReadCloser, error) {
	return a.client.StreamRawBytes(ctx, container.ID, from, to, stdTypes)
}

func (a *service) LogsBetweenDates(ctx context.Context, container container.Container, from time.Time, to time.Time, stdTypes container.StdType) (<-chan *container.LogEvent, error) {
	return a.client.LogsBetweenDates(ctx, container.ID, from, to, stdTypes)
}

func (a *service) LogHistogram(ctx context.Context, container container.Container, from time.Time, to time.Time, width time.Duration) (container.LogHistogram, error) {
	return a.client.LogHistogram(ctx, container.ID, from, to, width)
}

func (a *service) StreamLogs(ctx context.Context, container container.Container, from time.Time, stdTypes container.StdType, events chan<- *container.LogEvent) error {
	return a.client.StreamContainerLogs(ctx, container.ID, from, stdTypes, events)
}

func (a *service) ListContainers(ctx context.Context, labels container.ContainerLabels) ([]container.Container, error) {
	log.Debug().Interface("labels", labels).Msg("Listing containers from agent")
	return a.client.ListContainers(ctx, labels)
}

func (a *service) Host(ctx context.Context) (container.Host, error) {
	host, err := a.client.Host(ctx)
	if err != nil {
		if cached := a.host.Load(); cached != nil {
			h := *cached
			h.Available = false
			return h, err
		}
		return container.Host{Available: false}, err
	}

	a.host.Store(&host)
	return host, nil
}

func (a *service) SubscribeStats(ctx context.Context, stats chan<- container.ContainerStat) {
	go a.keepStreaming(ctx, "stats", func(ctx context.Context) error { return a.client.StreamStats(ctx, stats) })
}

func (a *service) SubscribeEvents(ctx context.Context, events chan<- container.ContainerEvent) {
	opened := func() {
		if a.needsResync.CompareAndSwap(true, false) {
			a.resyncConfig()
		}
	}
	go a.keepStreaming(ctx, "events", func(ctx context.Context) error { return a.client.StreamEvents(ctx, events, opened) })
}

func (a *service) SubscribeContainersStarted(ctx context.Context, containers chan<- container.Container) {
	go a.keepStreaming(ctx, "containers started", func(ctx context.Context) error { return a.client.StreamNewContainers(ctx, containers) })
}

// keepStreaming reopens an agent stream until ctx ends. An agent restart or a
// network blip ends the gRPC stream, and an agent that comes back under the
// same id is never republished, so nothing else would ever reopen it.
func (a *service) keepStreaming(ctx context.Context, name string, stream func(context.Context) error) {
	backoff := a.retryMin
	for {
		started := time.Now()
		err := stream(ctx)
		// A closed client is a removed agent: retrying would spin until ctx ends.
		if ctx.Err() != nil || a.client.closed() {
			return
		}
		a.needsResync.Store(true)
		// A stream that ran a while was healthy, so this is a fresh failure.
		if time.Since(started) > a.retryMax {
			backoff = a.retryMin
		}
		log.Warn().Err(err).Str("endpoint", a.client.endpoint).Str("stream", name).Dur("retry_in", backoff).Msg("agent stream ended, retrying")
		if !container.SleepOrDone(ctx, backoff) {
			return
		}
		backoff = container.NextBackoff(backoff, a.retryMax)
	}
}

func (a *service) ContainerAction(ctx context.Context, container container.Container, action container.ContainerAction) error {
	return a.client.ContainerAction(ctx, container.ID, action)
}

func (a *service) PruneHost(ctx context.Context, opts container.PruneOptions) (container.PruneResult, error) {
	return a.client.PruneHost(ctx, opts)
}

func (a *service) HealthLog(ctx context.Context, c container.Container) ([]container.HealthProbe, error) {
	return a.client.HealthLog(ctx, c.ID)
}

func (a *service) ScaleService(ctx context.Context, id string, replicas uint64) error {
	return a.client.ScaleService(ctx, id, replicas)
}

func (a *service) UpdateService(ctx context.Context, id string, check bool) error {
	return a.client.UpdateService(ctx, id, check)
}

func (a *service) InspectNetwork(ctx context.Context, name string) (container.Network, error) {
	return a.client.InspectNetwork(ctx, name)
}

func (a *service) InspectVolume(ctx context.Context, name string) (container.Volume, error) {
	return a.client.InspectVolume(ctx, name)
}

func (a *service) ListReclaimable(ctx context.Context) (container.ReclaimableItems, error) {
	return a.client.ListReclaimable(ctx)
}

func (a *service) UpdateContainer(ctx context.Context, c container.Container, progressCh chan<- container.UpdateProgress) (bool, error) {
	return a.client.UpdateContainer(ctx, c.ID, progressCh)
}

func (a *service) RollbackContainer(ctx context.Context, c container.Container, opts container.RollbackOptions, progressCh chan<- container.UpdateProgress) error {
	return a.client.RollbackContainer(ctx, c.ID, opts, progressCh)
}

func (a *service) CheckImageUpdate(ctx context.Context, c container.Container, force bool) (imagecheck.Result, error) {
	return a.client.CheckImageUpdate(ctx, c.ID, force)
}

func (a *service) Attach(ctx context.Context, c container.Container, events container.ExecEventReader, stdout io.Writer) error {
	cancelCtx, cancel := context.WithCancel(ctx)
	session, err := a.client.ContainerAttach(cancelCtx, c.ID)
	if err != nil {
		cancel()
		return err
	}

	var wg sync.WaitGroup

	wg.Go(func() {
		defer session.Writer.Close()
		defer cancel()

	loop:
		for {
			event, err := events.ReadEvent()
			if err != nil {
				if err != io.EOF {
					log.Error().Err(err).Msg("error reading event")
				}
				break
			}

			switch event.Type {
			case "userinput":
				if _, err := session.Writer.Write([]byte(event.Data)); err != nil {
					log.Error().Err(err).Msg("error writing to container")
					break loop
				}
			case "resize":
				if err := session.Resize(event.Width, event.Height); err != nil {
					log.Error().Err(err).Msg("error resizing terminal")
				}
			}
		}
	})

	wg.Go(func() {
		defer cancel()
		if _, err := io.Copy(stdout, session.Reader); err != nil {
			log.Error().Err(err).Msg("error copying stdout")
		}
	})

	wg.Wait()
	return nil
}

func (a *service) Exec(ctx context.Context, c container.Container, cmd []string, events container.ExecEventReader, stdout io.Writer) error {
	return a.client.Exec(ctx, c.ID, cmd, events, stdout)
}

// Held across store and send, so a resync can never send an older config after a newer one.
func (a *service) UpdateNotificationConfig(ctx context.Context, subscriptions []types.SubscriptionConfig, dispatchers []types.DispatcherConfig, version *int64, seen map[string]int64) error {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	a.notif = &notificationConfig{subscriptions: subscriptions, dispatchers: dispatchers, version: version, seen: seen}
	return a.client.UpdateNotificationConfig(ctx, subscriptions, dispatchers, version, seen)
}

func (a *service) UpdateCloudConfig(ctx context.Context, cloudConfig *types.CloudConfig, version *int64) error {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	a.cloud, a.cloudVersion, a.cloudSet = cloudConfig, version, true
	return a.client.UpdateCloudConfig(ctx, cloudConfig, version)
}

// resyncConfig re-sends the last pushed config. Nothing pushed yet means the
// hub has not started its notification manager, which broadcasts on its own.
// It runs detached: the subscriber that happened to reopen first may be a tab
// that closes mid-send. A failed send means the agent is gone again, and the
// drop that follows re-arms it.
func (a *service) resyncConfig() {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if a.notif != nil {
		if err := a.client.UpdateNotificationConfig(ctx, a.notif.subscriptions, a.notif.dispatchers, a.notif.version, a.notif.seen); err != nil {
			a.needsResync.Store(true)
			log.Warn().Err(err).Str("endpoint", a.client.endpoint).Msg("could not resync notification config to agent")
		}
	}
	if a.cloudSet {
		if err := a.client.UpdateCloudConfig(ctx, a.cloud, a.cloudVersion); err != nil {
			a.needsResync.Store(true)
			log.Warn().Err(err).Str("endpoint", a.client.endpoint).Msg("could not resync cloud config to agent")
		}
	}
}

func (a *service) GetNotificationStats(ctx context.Context) ([]types.SubscriptionStats, error) {
	return a.client.GetNotificationStats(ctx)
}
