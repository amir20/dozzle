package docker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/docker/swap"
	"github.com/amir20/dozzle/internal/container/histogram"
	"github.com/amir20/dozzle/internal/container/logparse"
	"github.com/amir20/dozzle/internal/imagecheck"
	"github.com/amir20/dozzle/internal/selfupdate"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	docker_types "github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
	"github.com/rs/zerolog/log"
)

// UpdateClient extends container.Client with Docker-specific update operations.
type UpdateClient interface {
	container.Client
	ImagePull(ctx context.Context, image string) (io.ReadCloser, error)
	ImageRepoDigests(ctx context.Context, imageID string) ([]string, error)
	ImageID(ctx context.Context, ref string) (string, error)
	ImageInspect(ctx context.Context, ref string) (image.InspectResponse, error)
	ContainerInspect(ctx context.Context, containerID string) (docker_types.InspectResponse, error)
	ContainerRemove(ctx context.Context, containerID string) error
	ContainerCreate(ctx context.Context, inspectResp docker_types.InspectResponse, name string) (string, error)
	NetworkDependents(ctx context.Context, id string, name string) ([]string, error)
	container.ServiceUpdater
	ContainerLogsTail(ctx context.Context, id string, lines int) (io.ReadCloser, error)
	FollowLogs(ctx context.Context, id string, since time.Time, stdType container.StdType) (io.ReadCloser, error)
	// SwapAPI is the engine client UpdateContainer swaps containers, and
	// cleans up images, with.
	SwapAPI() swap.API
}

var (
	selfContainerID = selfupdate.SelfID
	startSelfUpdate = selfupdate.Start
	startRejoin     = selfupdate.StartRejoin
	hostname        = os.Hostname
)

// isSelf reports whether id (Dozzle's 12-character form or a full id) is the
// container this process runs in.
func isSelf(id string) bool {
	self := selfContainerID()
	return self != "" && len(id) >= 12 && strings.HasPrefix(self, id)
}

// mayBeSelf reports whether a container could be Dozzle's own when that id is
// unknown (Podman's mountinfo never names it, for one). Recreating it in place
// would stop this process mid-update, so anything on a Dozzle image, or whose
// short id is this process's hostname, is refused.
func mayBeSelf(inspect docker_types.InspectResponse) bool {
	if selfContainerID() != "" || inspect.Config == nil {
		return false
	}
	if strings.Contains(swap.ImageRef(inspect.Config), "amir20/dozzle") {
		return true
	}
	h, err := hostname()
	return err == nil && len(h) >= 12 && strings.HasPrefix(inspect.ID, h)
}

type Service struct {
	client     UpdateClient
	store      *container.Store
	checker    *imagecheck.Checker
	histograms *histogram.Counter
}

// swapping has the containers being updated or rolled back. Two people can start one
// at once, in a swarm from two nodes, but it always runs here, on the container's host.
// Not in Service: a swarm node has one for itself and one for its peers.
var swapping sync.Map

var errSwapping = errors.New("this container is already being updated")

// lockSwap takes the container id, or the name, until unlock. A swap needs both: the
// replacement has another id, and the old container another name, while the swap still
// waits for the replacement to be healthy.
func lockSwap(host, key string) (unlock func(), err error) {
	key = host + "/" + key
	if _, busy := swapping.LoadOrStore(key, true); busy {
		return nil, errSwapping
	}
	return func() { swapping.Delete(key) }, nil
}

func NewService(client UpdateClient, labels container.ContainerLabels) *Service {
	statsCollector := NewStatsCollector(client, labels)
	return &Service{
		client:     client,
		store:      container.NewStore(context.Background(), client, statsCollector, labels),
		checker:    imagecheck.Shared(),
		histograms: histogram.NewCounter(),
	}
}

// Client returns the underlying docker client.
func (d *Service) Client() UpdateClient {
	return d.client
}

func (d *Service) RawLogs(ctx context.Context, container container.Container, from time.Time, to time.Time, stdTypes container.StdType) (io.ReadCloser, error) {
	reader, err := d.client.ContainerLogsBetweenDates(ctx, container.ID, from, to, stdTypes)
	if err != nil {
		return nil, err
	}

	in, out := io.Pipe()

	go func() {
		var err error
		if container.Tty {
			_, err = io.Copy(out, reader)
		} else {
			err = NewLogReader(reader, false).copyLines(out)
		}
		if err != nil {
			log.Error().Err(err).Msgf("error copying logs for container %s", container.ID)
		}
		// The reader sees the error, so a log cut short does not pass for a whole one.
		out.CloseWithError(err)
	}()

	return in, nil

}

func (d *Service) newLogReader(r io.Reader, tty bool) *LogReader {
	reader := NewLogReader(r, tty)
	// Podman can timestamp each fragment of the same line separately.
	reader.perFrameTime = d.client.Host().Runtime == "podman"
	return reader
}

func (d *Service) LogsBetweenDates(ctx context.Context, c container.Container, from time.Time, to time.Time, stdTypes container.StdType) (<-chan *container.LogEvent, error) {
	reader, err := d.client.ContainerLogsBetweenDates(ctx, c.ID, from, to, stdTypes)
	if err != nil {
		return nil, err
	}

	dockerReader := d.newLogReader(reader, c.Tty)
	g := logparse.NewEventGeneratorSince(ctx, dockerReader, c, from)
	return g.Events, nil
}

func (d *Service) LogHistogram(ctx context.Context, c container.Container, from time.Time, to time.Time, width time.Duration) (container.LogHistogram, error) {
	return d.histograms.Count(ctx, c.ID, from, to, width, func(ctx context.Context, lines int) (histogram.LineReader, io.Closer, error) {
		reader, err := d.client.ContainerLogsTail(ctx, c.ID, lines)
		if err != nil {
			return nil, nil, err
		}
		return d.newLogReader(reader, c.Tty), reader, nil
	})
}

// reopenWait is a variable so tests can shorten it.
var reopenWait = container.ReopenWait

// StreamLogs follows one run of a container. A follow can end while the container runs
// on: a socket proxy cuts one that was quiet for some minutes, and a daemon restart with
// live-restore ends them all. Nothing would announce the container again, so log alerts
// stayed silent until its next restart. The stream is opened again from its last line.
func (d *Service) StreamLogs(ctx context.Context, c container.Container, from time.Time, stdTypes container.StdType, events chan<- *container.LogEvent) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // closes the open stream

	reader, err := d.client.ContainerLogs(ctx, c.ID, from, stdTypes)
	if err != nil {
		return err
	}

	reopener := container.LogReopener{
		Container: c,
		Wait:      reopenWait,
		Stored:    func(ctx context.Context) (container.Container, error) { return d.store.FindContainer(ctx, c.ID, nil) },
		Current:   func(ctx context.Context) (container.Container, error) { return d.client.FindContainer(ctx, c.ID) },
		Open: func(ctx context.Context, last time.Time) (io.ReadCloser, error) {
			if last.IsZero() {
				last = from
			}
			return d.client.FollowLogs(ctx, c.ID, last, stdTypes)
		},
	}
	reopener.Opened()
	dockerReader := d.newLogReader(reader, c.Tty)
	dockerReader.reopen = func(last time.Time) io.Reader {
		reader.Close()
		next := reopener.Reopen(ctx, last)
		if next == nil {
			return nil // not a nil ReadCloser in a non-nil Reader
		}
		reader = next
		return reader
	}
	g := logparse.NewEventGenerator(ctx, dockerReader, c)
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

func (d *Service) FindContainer(ctx context.Context, id string, labels container.ContainerLabels) (container.Container, error) {
	return d.store.FindContainer(ctx, id, labels)
}

// HealthLog reads State.Health.Log from a fresh inspect.
func (d *Service) HealthLog(ctx context.Context, c container.Container) ([]container.HealthProbe, error) {
	inspect, err := d.client.ContainerInspect(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	return healthProbes(inspect.State), nil
}

func healthProbes(state *docker_types.State) []container.HealthProbe {
	if state == nil || state.Health == nil {
		return nil
	}
	probes := make([]container.HealthProbe, 0, len(state.Health.Log))
	for _, r := range state.Health.Log {
		if r == nil {
			continue
		}
		probes = append(probes, container.HealthProbe{Start: r.Start, End: r.End, ExitCode: r.ExitCode, Output: r.Output})
	}
	return probes
}

func (d *Service) ContainerAction(ctx context.Context, container container.Container, action container.ContainerAction) error {
	return d.client.ContainerActions(ctx, action, container.ID)
}

// CheckImageUpdate reports whether the registry serves a newer image than the
// one this container is running.
func (d *Service) CheckImageUpdate(ctx context.Context, c container.Container, force bool) (imagecheck.Result, error) {
	if imagecheck.Skipped(c.Labels) {
		log.Debug().Str("container", c.Name).Msg("image update check: skipped by label")
		return imagecheck.Result{Image: c.Image, Status: imagecheck.StatusSkipped, CheckedAt: time.Now()}, nil
	}

	inspect, err := d.client.ContainerInspect(ctx, c.ID)
	if err != nil {
		log.Debug().Err(err).Str("container", c.Name).Msg("image update check: inspect failed")
		return imagecheck.Result{}, err
	}

	// Inspect by image ID rather than by name. If a newer image was pulled
	// under the same tag but the container was never recreated, the container
	// is still running the old image and should report an available update.
	digests, err := d.client.ImageRepoDigests(ctx, inspect.Image)
	if err != nil {
		log.Debug().Err(err).Str("container", c.Name).Str("imageId", inspect.Image).Msg("image update check: image inspect failed")
		return imagecheck.Result{}, err
	}

	log.Debug().
		Str("container", c.Name).
		Str("ref", inspect.Config.Image).
		Str("imageId", inspect.Image).
		Msg("image update check: resolved local image")

	// Config.Image is the reference the container was created from, which is
	// what the registry must be queried for.
	// A rolled-back Dozzle runs from a bare image id and keeps its tag in a label.
	result := d.checker.Check(ctx, swap.ImageRef(inspect.Config), digests, force)
	return d.checker.WithVersions(ctx, result, inspect.Config.Labels), nil
}

func (d *Service) UpdateContainer(ctx context.Context, c container.Container, tag string, progressCh chan<- container.UpdateProgress) (bool, error) {
	defer close(progressCh)

	// Every send is unguarded, so the final done or rolled-back, which carries
	// the Result the update is recorded from, is never dropped because the
	// request ended. Every consumer drains progressCh until it is closed:
	// ContainerService.recorded, which records the Result and forwards to the
	// request only while it lasts, and the agent server, which keeps reading
	// after its stream fails.
	progress := func(p container.UpdateProgress) { progressCh <- p }
	fail := func(err error) (bool, error) {
		progress(container.UpdateProgress{Status: container.UpdateError, Error: err.Error()})
		return false, err
	}

	unlock, err := lockSwap(c.Host, c.ID)
	if err != nil {
		return fail(err)
	}
	defer unlock()

	// 1. Inspect container to get full config
	inspectResp, err := d.client.ContainerInspect(ctx, c.ID)
	if err != nil {
		return fail(fmt.Errorf("inspect failed: %w", err))
	}
	if inspectResp.Config == nil {
		return fail(fmt.Errorf("inspect failed: container has no config"))
	}
	unlockName, err := lockSwap(c.Host, inspectResp.Name)
	if err != nil {
		return fail(err)
	}
	defer unlockName()
	// Checked before the pull: there is nothing to pull for a container that
	// will not be swapped.
	if !swap.Running(inspectResp.State) {
		return fail(container.ErrNotRunning)
	}

	currentRef := swap.ImageRef(inspectResp.Config)
	imageName := currentRef
	tagMoved := false
	if tag != "" {
		switch {
		// Swarm replaces a service's tasks, Dozzle's own included.
		case c.Labels[container.SwarmServiceNameLabel] == "" && mayBeSelf(inspectResp):
			return fail(fmt.Errorf("%w for Dozzle's own container when it can't be identified", container.ErrTagUnsupported))
		case container.IsImageID(currentRef):
			return fail(fmt.Errorf("%w for a container created from an image id", container.ErrTagUnsupported))
		}
		if imageName, err = imagecheck.WithTag(currentRef, tag); err != nil {
			return fail(err)
		}
		// Parsed, so nginx is on latest and a digest behind the tag is no other tag.
		current, err := imagecheck.ParseReference(currentRef)
		tagMoved = err != nil || current.Tag != tag
	}

	// 2. Pull image with progress
	pull := func() (io.ReadCloser, error) { return d.client.ImagePull(ctx, imageName) }
	if err := swap.Pull(ctx, pull, progress); err != nil {
		return fail(err)
	}

	// 3. Compare what the tag resolves to now against what the container is
	// actually running. Reading this from the pull output instead would miss
	// the case where the newer image is already in the local store, which
	// happens whenever it was pulled or built before the container was
	// recreated.
	updated := false
	newImageID, err := d.client.ImageID(ctx, imageName)
	if err != nil {
		log.Warn().Err(err).Str("image", imageName).Msg("unable to resolve pulled image, falling back to recreate")
		updated = true
	} else {
		// Another tag of the same image still swaps, so the container follows
		// the tag that was asked for.
		updated = newImageID != inspectResp.Image || tagMoved
	}

	if !updated {
		progress(container.UpdateProgress{Status: container.UpdateUpToDate})
		return false, nil
	}

	// 4. Check if this is a swarm service
	serviceName := c.Labels[container.SwarmServiceNameLabel]
	if serviceName != "" {
		progress(container.UpdateProgress{Status: container.UpdateRecreating})
		serviceID := c.Labels[container.SwarmServiceIDLabel]
		err := d.client.UpdateService(ctx, serviceID, tag, false)
		// Not reported as failed: ContainerService asks a manager next.
		if errors.Is(err, container.ErrNotSwarmManager) {
			return false, err
		}
		if err != nil {
			return fail(fmt.Errorf("service update failed: %w", err))
		}
		progress(container.UpdateProgress{Status: container.UpdateDone})
		return true, nil
	}

	// 5. Standalone container: stopping Dozzle's own container would kill this
	// process mid-update, so a helper container does the swap.
	if isSelf(c.ID) {
		return startSelfUpdate(ctx, inspectResp.ID, imageName, progress)
	}
	if mayBeSelf(inspectResp) {
		progress(container.UpdateProgress{Status: container.UpdateError, Error: "Dozzle cannot identify its own container, so it cannot update it. Please update it manually."})
		return false, fmt.Errorf("cannot self-update: own container id is unknown")
	}

	// 6. Standalone container: swap it for one on the new image, keeping the
	// old one until the new one has stayed up.

	// The old image's own settings are dropped from the replacement so the
	// new image's defaults apply. It is still in the local store: nothing has
	// removed it yet, and the old container still uses it. Not cancellable,
	// so a client leaving now cannot make the replacement keep them.
	var oldImage *image.InspectResponse
	if img, err := d.client.ImageInspect(context.WithoutCancel(ctx), inspectResp.Image); err == nil {
		oldImage = &img
	} else {
		log.Warn().Err(err).Str("image", inspectResp.Image).Msg("could not inspect the old image, keeping its settings on the replacement")
	}

	labels := swap.PreviousLabels(inspectResp, oldImage, imageName)
	sameImage := newImageID == inspectResp.Image
	if sameImage {
		// Only the tag changed. The rollback target stays the image from before
		// this one, on the tag the container had then.
		labels = nil
		if old := inspectResp.Config.Labels; old[container.PreviousImageLabel] != "" {
			labels = map[string]string{container.PreviousTagLabel: cmp.Or(old[container.PreviousTagLabel], currentRef)}
		}
	}
	result, rejoinErr, err := d.swapAndRejoin(ctx, inspectResp, swap.Options{
		OldImage: oldImage,
		Ref:      imageName,
		Labels:   labels,
	}, progress)
	ctx = context.WithoutCancel(ctx)
	if err != nil {
		if result.RolledBack {
			undone := d.updateResult(ctx, inspectResp, oldImage, imageName, result.RestoredID, newImageID)
			undone.RolledBack, undone.OldStopped = true, result.OldStopped
			progress(container.UpdateProgress{Status: container.UpdateRolledBack, Error: err.Error(), Result: &undone})
			return false, fmt.Errorf("update rolled back: %w", err)
		}
		return fail(err)
	}
	done := d.updateResult(ctx, inspectResp, oldImage, imageName, result.NewID, newImageID)
	done.OldStopped = result.OldStopped

	if rejoinErr != nil {
		progress(container.UpdateProgress{Status: container.UpdateError, Error: rejoinErr.Error(), Result: &done})
		return true, rejoinErr
	}

	if !sameImage {
		swap.CleanupImage(ctx, d.client.SwapAPI(), inspectResp)
	}

	progress(container.UpdateProgress{Status: container.UpdateDone, Result: &done})
	return true, nil
}

// swapAndRejoin reports recreating, swaps old as opts describe, and moves the
// containers joined to old's network namespace (network_mode: service:x in
// compose), which lose it with the old container, onto whichever container
// holds it afterwards. From the swap on, ctx being cancelled is ignored: a
// client that disconnects must not leave the swap half done, and that
// includes Dozzle itself when it shares old's network.
//
// err is the swap's (with a failed rejoin after a rollback added to it), or a
// failure to list the dependents before anything was touched. rejoinErr is a
// failure to move them after a swap that committed.
func (d *Service) swapAndRejoin(ctx context.Context, old docker_types.InspectResponse, opts swap.Options, progress func(container.UpdateProgress)) (result swap.Result, rejoinErr error, err error) {
	progress(container.UpdateProgress{Status: container.UpdateRecreating})

	dependents, err := d.client.NetworkDependents(ctx, old.ID, strings.TrimPrefix(old.Name, "/"))
	if err != nil {
		return swap.Result{}, nil, fmt.Errorf("list dependents failed: %w", err)
	}

	ctx = context.WithoutCancel(ctx)
	opts.OnVerifying = func() { progress(container.UpdateProgress{Status: container.UpdateVerifying}) }
	opts.Podman = d.client.Host().Runtime == "podman"
	result, err = swap.Swap(ctx, d.client.SwapAPI(), old, opts)
	if err != nil {
		// A stopped old container took its namespace with it, so dependents
		// rejoin whichever container now holds the name.
		if result.OldStopped && result.RolledBack {
			if rejoinErr := d.rejoinDependents(ctx, dependents, old.ID, result.RestoredID); rejoinErr != nil {
				err = fmt.Errorf("%w; %v", err, rejoinErr)
			}
		}
		return result, nil, err
	}
	return result, d.rejoinDependents(ctx, dependents, old.ID, result.NewID), nil
}

// updateResult is what a swap of old (running oldImage, nil when it could not
// be inspected, and following ref) changed: newID runs now, on toImageID.
func (d *Service) updateResult(ctx context.Context, old docker_types.InspectResponse, oldImage *image.InspectResponse, ref, newID, toImageID string) container.UpdateResult {
	r := container.UpdateResult{
		OldID:       shortContainerID(old.ID),
		NewID:       shortContainerID(newID),
		FromImageID: old.Image,
		ToImageID:   toImageID,
		FromDigest:  swap.PreviousRef(oldImage, ref),
	}
	if old.State != nil {
		if startedAt, err := time.Parse(time.RFC3339Nano, old.State.StartedAt); err == nil {
			r.OldStartedAt = startedAt.UTC()
		}
	}
	if toImageID != "" {
		if img, err := d.client.ImageInspect(ctx, toImageID); err == nil {
			r.ToDigest = swap.PreviousRef(&img, ref)
		}
	}
	return r
}

// shortContainerID is the 12-character id the store keys containers by.
func shortContainerID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// rejoinDependents recreates every container in ids, which shared the network
// namespace of oldID, joined to newID instead. Each keeps its own image; one
// that was stopped is recreated but left stopped. newID is running: only a
// running container is swapped. Dozzle's own container is handed to the
// self-update helper, since recreating it here would stop this process halfway
// through.
func (d *Service) rejoinDependents(ctx context.Context, ids []string, oldID, newID string) error {
	var errs []error
	// The helper stops this process within seconds, so Dozzle goes last:
	// a dependent must not be left halfway through its recreate.
	var self *docker_types.InspectResponse
	var selfMode string
	for _, id := range ids {
		inspect, err := d.client.ContainerInspect(ctx, id)
		if err != nil {
			errs = append(errs, fmt.Errorf("inspect %s failed: %w", id[:min(12, len(id))], err))
			continue
		}
		name := strings.TrimPrefix(inspect.Name, "/")

		mode := string(inspect.HostConfig.NetworkMode)
		if ref := strings.TrimPrefix(mode, "container:"); strings.HasPrefix(oldID, ref) {
			// A reference by id is dead; one by name already finds the
			// replacement.
			mode = "container:" + newID
		}

		if isSelf(inspect.ID) {
			self, selfMode = &inspect, mode
			continue
		}
		if mayBeSelf(inspect) {
			errs = append(errs, fmt.Errorf("%s shares this container's network and may be Dozzle itself, recreate it manually", name))
			continue
		}

		log.Info().Str("container", name).Str("networkMode", mode).Msg("recreating container that shares the updated container's network")
		wasRunning := inspect.State != nil && inspect.State.Running
		hc := *inspect.HostConfig
		hc.NetworkMode = docker_types.NetworkMode(mode)
		inspect.HostConfig = &hc
		if err := d.recreateDependent(ctx, inspect, name, wasRunning); err != nil {
			errs = append(errs, err)
		}
	}
	if self != nil {
		if err := startRejoin(ctx, self.ID, selfMode); err != nil {
			errs = append(errs, fmt.Errorf("rejoin %s failed: %w", strings.TrimPrefix(self.Name, "/"), err))
		}
	}
	return errors.Join(errs...)
}

// recreateDependent replaces a container with one created from inspect. The
// old one is only stopped and removed once the new one exists, so a failed
// create loses nothing, and the anonymous volumes of a --rm container, which
// the engine removes on stop, stay referenced and survive.
func (d *Service) recreateDependent(ctx context.Context, inspect docker_types.InspectResponse, name string, wasRunning bool) error {
	rename := func(to string) error {
		_, err := d.client.SwapAPI().ContainerRename(ctx, inspect.ID, client.ContainerRenameOptions{NewName: to})
		return err
	}
	if err := rename(swap.OldName(name, inspect.ID)); err != nil {
		return fmt.Errorf("rename %s failed: %w", name, err)
	}
	restoreName := func() {
		if err := rename(name); err != nil {
			log.Warn().Err(err).Str("container", name).Str("id", shortContainerID(inspect.ID)).Msg("unable to give the container its name back")
		}
	}

	newID, err := d.client.ContainerCreate(ctx, inspect, name)
	if err != nil {
		restoreName()
		return fmt.Errorf("create %s failed: %w", name, err)
	}
	if wasRunning {
		if err := d.client.ContainerActions(ctx, container.Stop, inspect.ID); err != nil && !cerrdefs.IsNotFound(err) {
			if rmErr := d.client.ContainerRemove(ctx, newID); rmErr != nil {
				log.Warn().Err(rmErr).Str("container", name).Str("id", shortContainerID(newID)).Msg("unable to remove the unused replacement")
			} else {
				restoreName()
			}
			return fmt.Errorf("stop %s failed: %w", name, err)
		}
	}
	// A --rm container that ran is removed by the engine on stop.
	if !wasRunning || !inspect.HostConfig.AutoRemove {
		if err := d.client.ContainerRemove(ctx, inspect.ID); err != nil && !cerrdefs.IsNotFound(err) {
			log.Warn().Err(err).Str("container", swap.OldName(name, inspect.ID)).Msg("unable to remove the old container, remove it by hand")
		}
	}
	if wasRunning {
		if err := d.client.ContainerActions(ctx, container.Start, newID); err != nil {
			return fmt.Errorf("start %s failed: %w", name, err)
		}
	}
	return nil
}

func (d *Service) ListContainers(ctx context.Context, labels container.ContainerLabels) ([]container.Container, error) {
	return d.store.ListContainers(ctx, labels)
}

func (d *Service) Host(ctx context.Context) (container.Host, error) {
	host := d.client.Host()
	host.Reclaimable = d.store.Reclaimable()
	return host, nil
}

func (d *Service) PruneHost(ctx context.Context, opts container.PruneOptions) (container.PruneResult, error) {
	return d.store.Prune(ctx, opts)
}

func (d *Service) ListReclaimable(ctx context.Context) (container.ReclaimableItems, error) {
	lister, ok := d.client.(container.ReclaimableLister)
	if !ok {
		return container.ReclaimableItems{}, errors.ErrUnsupported
	}
	return lister.ListReclaimable(ctx)
}

func (d *Service) ScaleService(ctx context.Context, id string, replicas uint64) error {
	scaler, ok := d.client.(container.ServiceScaler)
	if !ok {
		return container.ErrNotSwarmManager
	}
	return scaler.ScaleService(ctx, id, replicas)
}

func (d *Service) UpdateService(ctx context.Context, id, tag string, check bool) error {
	return d.client.UpdateService(ctx, id, tag, check)
}

func (d *Service) InspectNetwork(ctx context.Context, name string) (container.Network, error) {
	inspector, ok := d.client.(container.ResourceInspector)
	if !ok {
		return container.Network{}, errors.ErrUnsupported
	}
	return inspector.InspectNetwork(ctx, name)
}

func (d *Service) InspectVolume(ctx context.Context, name string) (container.Volume, error) {
	inspector, ok := d.client.(container.ResourceInspector)
	if !ok {
		return container.Volume{}, errors.ErrUnsupported
	}
	return inspector.InspectVolume(ctx, name)
}

func (d *Service) SubscribeStats(ctx context.Context, stats chan<- container.ContainerStat) {
	d.store.SubscribeStats(ctx, stats)
}

func (d *Service) SubscribeEvents(ctx context.Context, events chan<- container.ContainerEvent) {
	d.store.SubscribeEvents(ctx, events)
}

func (d *Service) SubscribeContainersStarted(ctx context.Context, containers chan<- container.Container) {
	d.store.SubscribeNewContainers(ctx, containers)
}

func (d *Service) Attach(ctx context.Context, c container.Container, events container.ExecEventReader, stdout io.Writer) error {
	copyOutput := container.CopyRaw(stdout)
	if !c.Tty {
		copyOutput = func(r io.Reader) error {
			_, err := stdcopy.StdCopy(stdout, stdout, r)
			return err
		}
	}
	return container.RunSession(ctx, func(ctx context.Context) (*container.ExecSession, error) {
		return d.client.ContainerAttach(ctx, c.ID)
	}, events, copyOutput)
}

func (d *Service) Exec(ctx context.Context, c container.Container, cmd []string, events container.ExecEventReader, stdout io.Writer) error {
	// TTY mode outputs raw bytes without Docker's multiplexing headers.
	return container.RunSession(ctx, func(ctx context.Context) (*container.ExecSession, error) {
		return d.client.ContainerExec(ctx, c.ID, cmd)
	}, events, container.CopyRaw(stdout))
}
