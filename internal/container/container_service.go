package container

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"time"

	"github.com/amir20/dozzle/internal/imagecheck"
	"github.com/amir20/dozzle/internal/updatepolicy"
)

type ContainerService struct {
	clientService ClientService
	Container     Container
	// Services updates a swarm service when the container's own host is a worker,
	// which can't. May be nil.
	Services ServiceUpdater
}

func NewContainerService(clientService ClientService, container Container) *ContainerService {
	return &ContainerService{
		clientService: clientService,
		Container:     container,
	}
}

func (c *ContainerService) Host(ctx context.Context) (Host, error) {
	if c.clientService == nil {
		return Host{}, errors.ErrUnsupported
	}
	return c.clientService.Host(ctx)
}

func (c *ContainerService) RawLogs(ctx context.Context, from time.Time, to time.Time, stdTypes StdType) (io.ReadCloser, error) {
	return c.clientService.RawLogs(ctx, c.Container, from, to, stdTypes)
}

func (c *ContainerService) LogsBetweenDates(ctx context.Context, from time.Time, to time.Time, stdTypes StdType) (<-chan *LogEvent, error) {
	return c.clientService.LogsBetweenDates(ctx, c.Container, from, to, stdTypes)
}

func (c *ContainerService) LogHistogram(ctx context.Context, from time.Time, to time.Time, width time.Duration) (LogHistogram, error) {
	return c.clientService.LogHistogram(ctx, c.Container, from, to, width)
}

func (c *ContainerService) StreamLogs(ctx context.Context, from time.Time, stdTypes StdType, events chan<- *LogEvent) error {
	return c.clientService.StreamLogs(ctx, c.Container, from, stdTypes, events)
}

const (
	// StatsHold is how long HoldStats stays subscribed. An agent needs a few seconds
	// to open the stream.
	StatsHold = 10 * time.Second
	// FirstStatWait is how long a caller waits for a first sample. A host that sent
	// none by then has none to send, like Kubernetes without metrics-server.
	FirstStatWait = 5 * time.Second
)

// HoldStats starts the stats collector of this container's host, or restarts its idle
// timer, since stats only stream while someone wants them. It stays subscribed for
// StatsHold even when ctx ends first. The returned channel carries this container's
// samples until then. Nobody has to read it.
func (c *ContainerService) HoldStats(ctx context.Context) <-chan ContainerStat {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), StatsHold)
	host := make(chan ContainerStat, 64)
	own := make(chan ContainerStat, 8)
	c.clientService.SubscribeStats(ctx, host)
	go func() {
		defer cancel()
		defer close(own)
		for {
			select {
			case stat := <-host:
				if stat.ID == c.Container.ID {
					select {
					case own <- stat:
					default:
					}
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return own
}

// HealthLog reads the container's recent healthcheck runs live from the
// engine. A host that cannot read them returns errors.ErrUnsupported.
func (c *ContainerService) HealthLog(ctx context.Context) ([]HealthProbe, error) {
	reader, ok := c.clientService.(HealthLogReader)
	if !ok {
		return nil, errors.ErrUnsupported
	}
	return reader.HealthLog(ctx, c.Container)
}

// ErrNotAttached is returned for a network or volume the container does not use.
// Inspect is reached through a container the user can see, so it only ever
// reaches that container's own resources.
var ErrNotAttached = errors.New("the container does not use this network or volume")

// InspectNetwork reads one of the networks the container is attached to. A host
// that cannot inspect networks returns errors.ErrUnsupported.
func (c *ContainerService) InspectNetwork(ctx context.Context, name string) (Network, error) {
	if !slices.ContainsFunc(c.Container.Networks, func(n ContainerNetwork) bool { return n.Name == name }) {
		return Network{}, ErrNotAttached
	}
	inspector, ok := c.clientService.(HostResourceInspector)
	if !ok {
		return Network{}, errors.ErrUnsupported
	}
	return inspector.InspectNetwork(ctx, name)
}

// InspectVolume reads one of the volumes the container mounts. A host that
// cannot inspect volumes returns errors.ErrUnsupported.
func (c *ContainerService) InspectVolume(ctx context.Context, name string) (Volume, error) {
	if name == "" || !slices.ContainsFunc(c.Container.Mounts, func(m Mount) bool { return m.Name == name }) {
		return Volume{}, ErrNotAttached
	}
	inspector, ok := c.clientService.(HostResourceInspector)
	if !ok {
		return Volume{}, errors.ErrUnsupported
	}
	return inspector.InspectVolume(ctx, name)
}

// Action starts, stops, restarts or removes the container. A swarm task is
// refused a start or restart, see ErrSwarmTask.
func (c *ContainerService) Action(ctx context.Context, action ContainerAction) error {
	if (action == Start || action == Restart) && c.Container.Labels[SwarmServiceIDLabel] != "" {
		return ErrSwarmTask
	}
	return c.clientService.ContainerAction(ctx, c.Container, action)
}

// FollowedImage is the image reference the container follows. A rolled back one
// runs from a bare image id and keeps its tag in a label.
func (c Container) FollowedImage() string {
	// On any other image the label is stale: a tool that recreates containers copied it.
	if ref := c.Labels[ImageRefLabel]; ref != "" && IsImageID(c.Image) {
		return ref
	}
	return c.Image
}

// imageIDRef matches a container created from a bare image id.
var imageIDRef = regexp.MustCompile(`^(sha256:)?[0-9a-f]{12,64}$`)

// IsImageID reports whether ref is a bare image id rather than a reference a
// registry could serve.
func IsImageID(ref string) bool {
	return imageIDRef.MatchString(ref)
}

// Update pulls the container's image and, when it changed, swaps the
// container for one on it. tag moves it to another tag of the same image;
// empty keeps the one it follows. source is one of the UpdateSource* values. An
// update that ran, committed or undone, is added to Updates. A container
// labelled dev.dozzle.update=check is refused, whoever asks.
func (c *ContainerService) Update(ctx context.Context, source, tag string, progressCh chan<- UpdateProgress) (bool, error) {
	if updatepolicy.CheckOnly(c.Container.Labels) {
		close(progressCh)
		return false, ErrCheckOnly
	}
	var updated bool
	var err error
	ref := c.Container.FollowedImage()
	if tag != "" {
		if ref, err = imagecheck.WithTag(ref, tag); err != nil {
			close(progressCh)
			return false, err
		}
	}
	c.recorded(ctx, source, ref, progressCh, func(ch chan<- UpdateProgress) {
		defer close(ch)
		host := make(chan UpdateProgress)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for p := range host {
				ch <- p
			}
		}()
		updated, err = c.clientService.UpdateContainer(ctx, c.Container, tag, host)
		<-done
		if errors.Is(err, ErrNotSwarmManager) {
			updated, err = c.updateOnAManager(ctx, tag, ch)
		}
	})
	return updated, err
}

// updateOnAManager finishes the update of a swarm task on a worker. The worker has
// pulled the image and found it newer.
func (c *ContainerService) updateOnAManager(ctx context.Context, tag string, progress chan<- UpdateProgress) (bool, error) {
	// Like a swap under way, this outlives the request that started it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	err := ErrNotSwarmManager
	if c.Services != nil {
		err = c.Services.UpdateService(ctx, c.Container.Labels[SwarmServiceIDLabel], tag, false)
	}
	if err != nil {
		err = fmt.Errorf("service update failed: %w", err)
		progress <- UpdateProgress{Status: UpdateError, Error: err.Error()}
		return false, err
	}
	progress <- UpdateProgress{Status: UpdateDone}
	return true, nil
}

// Rollback swaps the container back to the image it ran before its last
// update, and adds the rollback to Updates once it is done.
func (c *ContainerService) Rollback(ctx context.Context, opts RollbackOptions, progressCh chan<- UpdateProgress) error {
	var err error
	ref := cmp.Or(c.Container.Labels[PreviousTagLabel], c.Container.FollowedImage())
	c.recorded(ctx, UpdateSourceRollback, ref, progressCh, func(ch chan<- UpdateProgress) {
		err = c.clientService.RollbackContainer(ctx, c.Container, opts, ch)
	})
	return err
}

// recorded runs fn with a progress channel of its own, forwards everything to
// progressCh, and records the result the last progress carries, under the
// image reference ref. fn's client closes the channel it is given; progressCh
// is closed here once fn is done.
func (c *ContainerService) recorded(ctx context.Context, source, ref string, progressCh chan<- UpdateProgress, fn func(chan<- UpdateProgress)) {
	inner := make(chan UpdateProgress)
	var result *UpdateResult
	forwarded := make(chan struct{})
	go func() {
		defer close(forwarded)
		defer close(progressCh)
		for p := range inner {
			if p.Result != nil {
				result = p.Result
			}
			// The caller stops reading when its request ends; the rest is
			// drained so fn never blocks.
			select {
			case progressCh <- p:
			case <-ctx.Done():
			}
		}
	}()
	fn(inner)
	<-forwarded
	if result != nil {
		Updates.Add(newUpdateRecord(c.Container, source, ref, *result, time.Now()))
	}
}

func (c *ContainerService) CheckImageUpdate(ctx context.Context, force bool) (imagecheck.Result, error) {
	result, err := c.clientService.CheckImageUpdate(ctx, c.Container, force)
	// A swarm task's image reads the same whether swarm added the digest or the stack
	// file has it. Only a manager knows.
	if id := c.Container.Labels[SwarmServiceIDLabel]; err == nil && result.UpdateAvailable() && id != "" && c.Services != nil {
		if errors.Is(c.Services.UpdateService(ctx, id, "", true), ErrServicePinned) {
			result.Status = imagecheck.StatusPinned
		}
	}
	return result, err
}

func (c *ContainerService) Attach(ctx context.Context, events ExecEventReader, stdout io.Writer) error {
	return c.clientService.Attach(ctx, c.Container, events, stdout)
}

func (c *ContainerService) Exec(ctx context.Context, cmd []string, events ExecEventReader, stdout io.Writer) error {
	return c.clientService.Exec(ctx, c.Container, cmd, events, stdout)
}
