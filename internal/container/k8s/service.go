package k8s

import (
	"context"
	"fmt"
	"io"
	"slices"
	"sync"

	"github.com/rs/zerolog/log"

	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/histogram"
	"github.com/amir20/dozzle/internal/container/logparse"
	"github.com/amir20/dozzle/internal/imagecheck"
)

type Service struct {
	client     *Client
	store      *container.Store
	histograms *histogram.Counter
	checker    *imagecheck.Checker
	// NodeHost returns the host for a node name. Set by the manager that watches the nodes.
	NodeHost func(name string) (container.Host, bool)
}

func NewService(client *Client, labels container.ContainerLabels) *Service {
	statsCollector, err := NewStatsCollector(client, labels)
	if err != nil {
		log.Fatal().Err(err).Msg("Could not create k8s stats collector")
	}
	return &Service{
		client:     client,
		store:      container.NewStore(context.Background(), client, statsCollector, labels),
		histograms: histogram.NewCounter(),
		checker:    imagecheck.Shared(),
	}
}

// Client returns the underlying k8s client.
func (k *Service) Client() *Client {
	return k.client
}

func (k *Service) FindContainer(ctx context.Context, id string, labels container.ContainerLabels) (container.Container, error) {
	// Matched in memory: the store would list every pod again to apply the labels.
	c, err := k.store.FindContainer(ctx, id, nil)
	if err == nil && !container.MatchesLabels(c.Labels, labels) {
		return container.Container{}, container.ErrContainerNotFound
	}
	return c, err
}

func (k *Service) ListContainers(ctx context.Context, labels container.ContainerLabels) ([]container.Container, error) {
	list, err := k.store.ListContainers(ctx, nil)
	return slices.DeleteFunc(list, func(c container.Container) bool { return !container.MatchesLabels(c.Labels, labels) }), err
}

func (k *Service) RolloutRestart(ctx context.Context, namespace, kind, name string) error {
	return k.client.RolloutRestart(ctx, namespace, kind, name)
}

func (k *Service) Host(ctx context.Context) (container.Host, error) {
	return k.client.Host(), nil
}

// HostOf is the node c runs on. Host is only the first node, since one client serves
// the whole cluster. A node not seen yet still has its name, which is its ID.
func (k *Service) HostOf(c container.Container) container.Host {
	if k.NodeHost != nil {
		if host, ok := k.NodeHost(c.Host); ok {
			return host
		}
	}
	return container.Host{ID: c.Host, Name: c.Host, Type: "k8s"}
}

func (k *Service) ContainerAction(ctx context.Context, container container.Container, action container.ContainerAction) error {
	return k.client.ContainerActions(ctx, action, container.ID)
}

func (k *Service) LogsBetweenDates(ctx context.Context, c container.Container, from time.Time, to time.Time, stdTypes container.StdType) (<-chan *container.LogEvent, error) {
	reader, err := k.client.ContainerLogsBetweenDates(ctx, c.ID, from, to, stdTypes)
	if err != nil {
		return nil, err
	}

	k8sReader := NewLogReader(reader)
	g := logparse.NewEventGenerator(ctx, k8sReader, c)
	return g.Events, nil
}

// LogHistogram counts the current run only: the previous one is served by a
// separate request that cannot be tailed together with this one.
func (k *Service) LogHistogram(ctx context.Context, c container.Container, from time.Time, to time.Time, width time.Duration) (container.LogHistogram, error) {
	return k.histograms.Count(ctx, c.ID, from, to, width, func(ctx context.Context, lines int) (histogram.LineReader, io.Closer, error) {
		reader, err := k.client.ContainerLogsTail(ctx, c.ID, lines)
		if err != nil {
			return nil, nil, err
		}
		return NewLogReader(reader), reader, nil
	})
}

func (k *Service) RawLogs(ctx context.Context, container container.Container, from time.Time, to time.Time, stdTypes container.StdType) (io.ReadCloser, error) {
	return k.client.ContainerLogsBetweenDates(ctx, container.ID, from, to, stdTypes)
}

// reopenWait is how long a container has to still be running after its log stream ends
// before the stream counts as dropped. A container that exited can read as running
// until the kubelet reports it.
var reopenWait = 3 * time.Second

// StreamLogs follows one run of a container. The API server and the kubelet both drop
// a follow now and then while the container runs on, and nothing would announce it
// again, so the stream is opened again from its last line. The reader does that itself:
// to the event generator it is one stream, so no line reads as left over from another.
func (k *Service) StreamLogs(ctx context.Context, c container.Container, from time.Time, stdTypes container.StdType, events chan<- *container.LogEvent) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // closes the open stream

	reader, err := k.client.ContainerLogs(ctx, c.ID, from, stdTypes)
	if err != nil {
		return err
	}
	logs := NewLogReader(reader)
	wait, reached := reopenWait, time.Time{}
	logs.reopen = func(last time.Time) io.Reader {
		reader.Close()
		// A stream that opens and ends with nothing new backs off like one that won't open.
		if last.After(reached) {
			wait, reached = reopenWait, last
		}
		for k.stillRunning(ctx, c, wait) {
			wait = container.NextBackoff(wait, 30*time.Second)
			// Asked for directly: after an outage the store can still show the old run,
			// and the logs would be the next one's.
			now, err := k.client.FindContainer(ctx, c.ID)
			if err == nil && !sameRun(now, c) {
				return nil
			}
			if err == nil {
				if last.IsZero() {
					reader, err = k.client.ContainerLogs(ctx, c.ID, from, stdTypes)
				} else {
					reader, err = k.client.followLogs(ctx, c.ID, last, nil)
				}
			}
			if err == nil {
				return reader
			}
			log.Debug().Err(err).Str("container", c.Name).Msg("could not reopen log stream, retrying")
		}
		return nil
	}
	return follow(ctx, logs, c, events)
}

func sameRun(now, c container.Container) bool {
	return now.State == "running" && now.StartedAt.Equal(c.StartedAt)
}

// stillRunning waits out wait and reports whether c is on the same run all along.
func (k *Service) stillRunning(ctx context.Context, c container.Container, wait time.Duration) bool {
	for deadline := time.Now().Add(wait); ; {
		now, err := k.store.FindContainer(ctx, c.ID, nil)
		if err != nil || !sameRun(now, c) {
			return false
		}
		if !time.Now().Before(deadline) {
			return true
		}
		if !container.SleepOrDone(ctx, min(500*time.Millisecond, wait)) {
			return false
		}
	}
}

func follow(ctx context.Context, k8sReader *LogReader, c container.Container, events chan<- *container.LogEvent) error {
	g := logparse.NewEventGenerator(ctx, k8sReader, c)
	for event := range g.Events {
		select {
		case events <- event:
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	select {
	case e := <-g.Errors:
		return e
	default:
		return nil
	}
}

func (k *Service) SubscribeStats(ctx context.Context, stats chan<- container.ContainerStat) {
	k.store.SubscribeStats(ctx, stats)
}

func (k *Service) SubscribeEvents(ctx context.Context, events chan<- container.ContainerEvent) {
	k.store.SubscribeEvents(ctx, events)
}

func (k *Service) SubscribeContainersStarted(ctx context.Context, containers chan<- container.Container) {
	k.store.SubscribeNewContainers(ctx, containers)
}

// CheckImageUpdate compares the digest the pod status records against the
// registry. Dozzle never rolls the image out itself; a rollout restart does that
// for a tag like :latest, and anything else is the cluster's own deploy process.
// Registries that need imagePullSecrets report auth-required unless the same
// logins are mounted as a Docker config, since reading secrets is a permission
// Dozzle does not ask for.
func (k *Service) CheckImageUpdate(ctx context.Context, c container.Container, force bool) (imagecheck.Result, error) {
	if imagecheck.Skipped(c.Labels) {
		return imagecheck.Result{Image: c.Image, Status: imagecheck.StatusSkipped, CheckedAt: time.Now()}, nil
	}

	var digests []string
	if c.ImageDigest != "" {
		digests = []string{c.ImageDigest}
	}
	// Pod labels are not the image's, so both versions come from the registry.
	return k.checker.WithVersions(ctx, k.checker.Check(ctx, c.Image, digests, force), nil), nil
}

func (k *Service) UpdateContainer(ctx context.Context, c container.Container, progressCh chan<- container.UpdateProgress) (bool, error) {
	defer close(progressCh)
	return false, fmt.Errorf("update container is not supported in Kubernetes mode")
}

// RollbackContainer is not supported: Dozzle never rolls a pod's image out, so
// it has nothing to roll back. The cluster's own deploy process owns that.
func (k *Service) RollbackContainer(ctx context.Context, c container.Container, _ container.RollbackOptions, progressCh chan<- container.UpdateProgress) error {
	defer close(progressCh)
	err := fmt.Errorf("%w in Kubernetes mode", container.ErrRollbackUnsupported)
	select {
	case progressCh <- container.UpdateProgress{Status: container.UpdateError, Error: err.Error()}:
	case <-ctx.Done():
	}
	return err
}

func (k *Service) Attach(ctx context.Context, c container.Container, events container.ExecEventReader, stdout io.Writer) error {
	cancelCtx, cancel := context.WithCancel(ctx)
	session, err := k.client.ContainerAttach(cancelCtx, c.ID)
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

func (k *Service) Exec(ctx context.Context, c container.Container, cmd []string, events container.ExecEventReader, stdout io.Writer) error {
	cancelCtx, cancel := context.WithCancel(ctx)
	session, err := k.client.ContainerExec(cancelCtx, c.ID, cmd)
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
