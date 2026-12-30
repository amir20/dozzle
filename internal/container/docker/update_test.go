package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/docker/swap"
	"github.com/amir20/dozzle/internal/container/docker/swap/swaptest"
	docker_types "github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	appID      = "abc0000000000000000000000000000000000000000000000000000000000000"
	olderImage = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	oldImageID = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	newImageID = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
)

// updateClient is an engine for UpdateContainer: the swap runs against the
// embedded fake, and the rest is canned. The nil UpdateClient panics on any
// call a test did not expect.
type updateClient struct {
	UpdateClient
	engine *swaptest.Fake

	pullBody string
	// pulled is every reference pulled.
	pulled []string
	// images are shared with engine, which the image cleanup runs against.
	images     map[string]image.InspectResponse
	dependents []string
	// calls are what rejoinDependents asked for.
	calls []string
}

func (u *updateClient) ContainerInspect(ctx context.Context, id string) (docker_types.InspectResponse, error) {
	result, err := u.engine.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	return result.Container, err
}

func (u *updateClient) ImagePull(_ context.Context, ref string) (io.ReadCloser, error) {
	u.pulled = append(u.pulled, ref)
	return io.NopCloser(strings.NewReader(u.pullBody)), nil
}

func (u *updateClient) UpdateService(_ context.Context, id, tag string, _ bool) error {
	u.calls = append(u.calls, "service "+id+" "+tag)
	return nil
}

func (u *updateClient) ImageID(context.Context, string) (string, error) {
	return newImageID, nil
}

func (u *updateClient) ImageInspect(_ context.Context, ref string) (image.InspectResponse, error) {
	img, ok := u.images[ref]
	if !ok {
		return image.InspectResponse{}, errors.New("no such image")
	}
	return img, nil
}

func (u *updateClient) NetworkDependents(context.Context, string, string) ([]string, error) {
	return u.dependents, nil
}

func (u *updateClient) SwapAPI() swap.API { return u.engine }

func (u *updateClient) ContainerActions(_ context.Context, action container.ContainerAction, id string) error {
	u.calls = append(u.calls, string(action)+" "+id)
	return nil
}

func (u *updateClient) ContainerRemove(_ context.Context, id string) error {
	u.calls = append(u.calls, "remove "+id)
	return nil
}

func (u *updateClient) Host() container.Host { return container.Host{Runtime: "docker"} }

func (u *updateClient) ContainerCreate(_ context.Context, inspect docker_types.InspectResponse, name string) (string, error) {
	u.calls = append(u.calls, "create "+name+" "+string(inspect.HostConfig.NetworkMode))
	return "new-" + name, nil
}

func appInspect(labels map[string]string) docker_types.InspectResponse {
	return docker_types.InspectResponse{
		ID:         appID,
		Name:       "/app",
		Image:      oldImageID,
		State:      &docker_types.State{Running: true, Status: "running"},
		Config:     &docker_types.Config{Image: "nginx:latest", Labels: labels},
		HostConfig: &docker_types.HostConfig{NetworkMode: "bridge"},
	}
}

func newUpdateClient(t *testing.T, old docker_types.InspectResponse) *updateClient {
	swaptest.FastTimings(t)
	prevID, prevHost := selfContainerID, hostname
	t.Cleanup(func() { selfContainerID, hostname = prevID, prevHost })
	selfContainerID = func() string { return "" }
	hostname = func() (string, error) { return "somehost", nil }

	images := map[string]image.InspectResponse{
		oldImageID: {ID: oldImageID, RepoDigests: []string{"ghcr.io/other/nginx@sha256:aaa", "nginx@sha256:bbb"}},
		// Left dangling by the update before last.
		olderImage: {ID: olderImage},
	}
	engine := swaptest.New(old)
	engine.Images = images
	return &updateClient{
		engine:   engine,
		pullBody: `{"status":"Downloading","id":"layer1","progressDetail":{"current":1,"total":2}}`,
		images:   images,
	}
}

type updateRun struct {
	statuses []string
	last     container.UpdateProgress
	updated  bool
	err      error
}

func runUpdate(cli *updateClient) updateRun { return runUpdateToTag(cli, "") }

func runUpdateToTag(cli *updateClient, tag string) updateRun {
	svc := &Service{client: cli}
	ch := make(chan container.UpdateProgress, 100)
	updated, err := svc.UpdateContainer(context.Background(), container.Container{ID: appID, Name: "app"}, tag, ch)
	run := updateRun{updated: updated, err: err}
	for p := range ch {
		if len(run.statuses) == 0 || run.statuses[len(run.statuses)-1] != p.Status {
			run.statuses = append(run.statuses, p.Status)
		}
		run.last = p
	}
	return run
}

func TestUpdateContainerSwapsAndStampsLabels(t *testing.T) {
	cli := newUpdateClient(t, appInspect(map[string]string{container.PreviousRefLabel: "nginx@sha256:stale"}))
	run := runUpdate(cli)

	require.NoError(t, run.err)
	assert.True(t, run.updated)
	assert.Equal(t, []string{"pulling", "recreating", "verifying", "done"}, run.statuses)
	assert.Equal(t, []string{
		"rename " + appID + " app-dozzle-old-abc000000000",
		"create app",
		"stop " + appID,
		"start new1",
		"remove " + appID,
	}, cli.engine.Calls, "the old container goes only after the new one stayed up")

	labels := cli.engine.Created[0].Config.Labels
	assert.Equal(t, oldImageID, labels[container.PreviousImageLabel])
	assert.Equal(t, "nginx@sha256:bbb", labels[container.PreviousRefLabel], "the digest of the repository the tag names")
	assert.Empty(t, cli.engine.RemovedImages, "the first update has no image before the previous one")

	require.NotNil(t, run.last.Result, "done carries what the update changed")
	assert.Equal(t, container.UpdateResult{
		OldID:       appID[:12],
		NewID:       "new1",
		FromImageID: oldImageID,
		ToImageID:   newImageID,
		FromDigest:  "nginx@sha256:bbb",
		OldStopped:  true,
	}, *run.last.Result)
}

func TestUpdateContainerLocalImageHasNoPreviousRef(t *testing.T) {
	cli := newUpdateClient(t, appInspect(map[string]string{container.PreviousRefLabel: "nginx@sha256:stale"}))
	cli.images[oldImageID] = image.InspectResponse{ID: oldImageID}
	run := runUpdate(cli)

	require.NoError(t, run.err)
	labels := cli.engine.Created[0].Config.Labels
	assert.Equal(t, oldImageID, labels[container.PreviousImageLabel])
	assert.NotContains(t, labels, container.PreviousRefLabel, "a built image has no digest, and the old container's is stale")
}

// A rollback stopped the old container, so anything joined to its network
// namespace lost it and has to rejoin the restored one.
func TestUpdateContainerRollbackRejoinsDependents(t *testing.T) {
	cli := newUpdateClient(t, appInspect(map[string]string{container.PreviousImageLabel: olderImage}))
	cli.engine.StartErrFor = "new1"
	cli.engine.Containers["dep-id"] = docker_types.InspectResponse{
		ID:         "dep-id",
		Name:       "/dep",
		State:      &docker_types.State{Running: true},
		Config:     &docker_types.Config{},
		HostConfig: &docker_types.HostConfig{NetworkMode: "container:" + appID},
	}
	cli.dependents = []string{"dep-id"}
	run := runUpdate(cli)

	require.ErrorContains(t, run.err, "rolled back")
	assert.False(t, run.updated)
	assert.Equal(t, []string{"pulling", "recreating", "rolled-back"}, run.statuses)
	assert.Contains(t, run.last.Error, "start replacement")
	assert.Equal(t, []string{"create dep container:" + appID, "stop dep-id", "remove dep-id", "start new-dep"}, cli.calls)
	assert.Empty(t, cli.engine.RemovedImages, "no image is cleaned up after a rollback")
	require.NotNil(t, run.last.Result)
	assert.True(t, run.last.Result.RolledBack)
	assert.True(t, run.last.Result.OldStopped, "the caller can tell that dependents were moved")
	assert.Equal(t, appID[:12], run.last.Result.NewID, "the old container runs again")
}

func TestUpdateContainerRejoinsDependentsAfterCommit(t *testing.T) {
	cli := newUpdateClient(t, appInspect(nil))
	cli.engine.NewIDs = []string{"new-app"}
	cli.engine.Containers["dep-id"] = docker_types.InspectResponse{
		ID:         "dep-id",
		Name:       "/dep",
		State:      &docker_types.State{Running: true},
		Config:     &docker_types.Config{},
		HostConfig: &docker_types.HostConfig{NetworkMode: "container:" + appID},
	}
	cli.dependents = []string{"dep-id"}
	run := runUpdate(cli)

	require.NoError(t, run.err)
	assert.Equal(t, []string{"create dep container:new-app", "stop dep-id", "remove dep-id", "start new-dep"}, cli.calls)
}

func TestUpdateContainerToTag(t *testing.T) {
	cli := newUpdateClient(t, appInspect(nil))
	run := runUpdateToTag(cli, "1.27")

	require.NoError(t, run.err)
	assert.True(t, run.updated)
	assert.Equal(t, []string{"nginx:1.27"}, cli.pulled)
	assert.Equal(t, "nginx:1.27", cli.engine.Created[0].Config.Image, "the replacement follows the new tag")
	assert.Equal(t, oldImageID, cli.engine.Created[0].Config.Labels[container.PreviousImageLabel], "it can be rolled back")
	assert.Equal(t, "nginx:latest", cli.engine.Created[0].Config.Labels[container.PreviousTagLabel], "to the tag it had")
}

// Pinning latest to the version it already is has to change the tag it follows.
func TestUpdateContainerToTagOfTheSameImage(t *testing.T) {
	old := appInspect(nil)
	old.Image = newImageID
	cli := newUpdateClient(t, old)

	for ref, tag := range map[string]string{"nginx:latest": "latest", "nginx": "latest", "nginx:1.28@sha256:bbb": "1.28"} {
		old.Config.Image = ref
		assert.Equal(t, []string{"pulling", "up-to-date"}, runUpdateToTag(cli, tag).statuses, "%s already follows %s", ref, tag)
		assert.Empty(t, cli.engine.Created)
	}

	run := runUpdateToTag(cli, "1.27")
	require.NoError(t, run.err)
	assert.Equal(t, "nginx:1.27", cli.engine.Created[0].Config.Image)
}

// Naming the version latest already runs changes no code, so what could be rolled
// back to before still can.
func TestUpdateContainerToTagOfTheSameImageKeepsTheRollbackTarget(t *testing.T) {
	old := updatedApp(nil)
	old.Image = newImageID
	cli := newUpdateClient(t, old)
	require.NoError(t, runUpdateToTag(cli, "1.27").err)

	labels := cli.engine.Created[0].Config.Labels
	assert.Equal(t, olderImage, labels[container.PreviousImageLabel])
	assert.Equal(t, "nginx@sha256:older", labels[container.PreviousRefLabel])
	assert.Equal(t, "nginx:latest", labels[container.PreviousTagLabel])
	assert.Empty(t, cli.engine.RemovedImages)
}

// A rolled back container runs from an image id and keeps its tag in a label.
func TestUpdateContainerToTagAfterRollback(t *testing.T) {
	old := appInspect(map[string]string{swap.ImageRefLabel: "nginx:1.28"})
	old.Config.Image = oldImageID
	cli := newUpdateClient(t, old)
	run := runUpdateToTag(cli, "1.27")

	require.NoError(t, run.err)
	assert.Equal(t, "nginx:1.27", cli.engine.Created[0].Config.Image)
	assert.NotContains(t, cli.engine.Created[0].Config.Labels, swap.ImageRefLabel)
}

// A --rm container is recreated on a rollback, and must keep following its own tag.
func TestUpdateContainerToTagRollbackKeepsTheOldTag(t *testing.T) {
	old := appInspect(nil)
	old.HostConfig.AutoRemove = true
	cli := newUpdateClient(t, old)
	cli.engine.StartErrFor = "new1"
	run := runUpdateToTag(cli, "1.27")

	require.ErrorContains(t, run.err, "rolled back")
	require.Len(t, cli.engine.Created, 2)
	restored := cli.engine.Created[1].Config
	assert.Equal(t, oldImageID, restored.Image)
	assert.Equal(t, "nginx:latest", restored.Labels[swap.ImageRefLabel])
}

func TestUpdateContainerToTagRefused(t *testing.T) {
	tests := map[string]struct {
		tag   string
		setup func(*docker_types.InspectResponse)
		want  error
	}{
		"dozzle":   {"v11", func(i *docker_types.InspectResponse) { i.Config.Image = "amir20/dozzle:latest" }, container.ErrTagUnsupported},
		"image id": {"1.27", func(i *docker_types.InspectResponse) { i.Config.Image = oldImageID }, container.ErrTagUnsupported},
		"bad tag":  {"1.27@sha256:abc", func(*docker_types.InspectResponse) {}, nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			old := appInspect(map[string]string{})
			tt.setup(&old)
			cli := newUpdateClient(t, old)
			run := runUpdateToTag(cli, tt.tag)
			require.Error(t, run.err)
			if tt.want != nil {
				require.ErrorIs(t, run.err, tt.want)
			}
			assert.Equal(t, []string{"error"}, run.statuses)
			assert.Empty(t, cli.pulled)
			assert.Empty(t, cli.engine.Calls)
		})
	}
}

// Swarm swaps Dozzle's own task, so its service moves like any other.
func TestUpdateContainerToTagMovesDozzleAsAService(t *testing.T) {
	old := appInspect(nil)
	old.Config.Image = "amir20/dozzle:v10@sha256:abc"
	labels := map[string]string{container.SwarmServiceNameLabel: "dozzle", container.SwarmServiceIDLabel: "svc1"}
	for name, tt := range map[string]struct {
		labels map[string]string
		want   error
	}{
		"service":    {labels, nil},
		"standalone": {nil, container.ErrTagUnsupported},
	} {
		t.Run(name, func(t *testing.T) {
			cli := newUpdateClient(t, old)
			updated, err := (&Service{client: cli}).UpdateContainer(t.Context(), container.Container{ID: appID, Name: "app", Labels: tt.labels}, "v11", make(chan container.UpdateProgress, 100))
			require.ErrorIs(t, err, tt.want)
			assert.Equal(t, tt.want == nil, updated)
			if updated {
				assert.Equal(t, []string{"service svc1 v11"}, cli.calls)
			}
		})
	}
}

// Dozzle's own container goes through its helper, which is told the tag asked for.
func TestUpdateContainerToTagHandsDozzleToItsHelper(t *testing.T) {
	prevID, prevStart := selfContainerID, startSelfUpdate
	t.Cleanup(func() { selfContainerID, startSelfUpdate = prevID, prevStart })
	var ref string
	startSelfUpdate = func(_ context.Context, _, r string, _ func(container.UpdateProgress)) (bool, error) {
		ref = r
		return true, nil
	}
	old := appInspect(nil)
	old.Config.Image = "amir20/dozzle:v11"
	cli := newUpdateClient(t, old)
	selfContainerID = func() string { return appID }
	run := runUpdateToTag(cli, "v10")
	require.NoError(t, run.err)
	assert.Equal(t, "amir20/dozzle:v10", ref)
	assert.Empty(t, cli.engine.Calls, "nothing is swapped from inside Dozzle")
}

// A stopped container is refused before anything is pulled, whoever asked.
func TestUpdateContainerRefusesStoppedContainer(t *testing.T) {
	old := appInspect(nil)
	old.State = &docker_types.State{Status: "exited", ExitCode: 0}
	cli := newUpdateClient(t, old)
	cli.pullBody = "not json, so a pull would fail the test differently"
	run := runUpdate(cli)

	require.ErrorIs(t, run.err, container.ErrNotRunning)
	assert.False(t, run.updated)
	assert.Equal(t, []string{"error"}, run.statuses)
	assert.Equal(t, container.ErrNotRunning.Error(), run.last.Error)
	assert.Empty(t, cli.engine.Calls)
}

// What CleanupImage removes is tested in package swap; this is that it runs
// once the update committed.
func TestUpdateContainerCleansUpAfterCommit(t *testing.T) {
	cli := newUpdateClient(t, appInspect(map[string]string{container.PreviousImageLabel: olderImage}))
	run := runUpdate(cli)

	require.NoError(t, run.err)
	assert.Equal(t, "done", run.last.Status)
	assert.Equal(t, []string{olderImage}, cli.engine.RemovedImages, "the image just replaced stays as the rollback target")
}

func TestUpdateContainerPullErrorDetail(t *testing.T) {
	cli := newUpdateClient(t, appInspect(nil))
	cli.pullBody = `{"status":"Pulling from library/nginx","id":"latest"}` + "\n" +
		`{"errorDetail":{"message":"manifest unknown"},"error":"manifest unknown"}`
	run := runUpdate(cli)

	require.ErrorContains(t, run.err, "manifest unknown")
	assert.False(t, run.updated)
	assert.Equal(t, "error", run.last.Status)
	assert.Contains(t, run.last.Error, "manifest unknown")
	assert.Empty(t, cli.engine.Calls, "nothing is recreated")
}

// The request ending mid-swap must not lose the update's record: the final
// progress carries the Result, and it is recorded even though nobody reads it.
func TestUpdateRecordedAfterRequestCancelled(t *testing.T) {
	cli := newUpdateClient(t, appInspect(nil))
	svc := &Service{client: cli}
	c := container.Container{ID: appID, Name: "app", Host: fmt.Sprintf("cancelled-%d", time.Now().UnixNano())}
	cs := container.NewContainerService(svc, c)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	progressCh := make(chan container.UpdateProgress)
	go func() {
		for p := range progressCh {
			if p.Status == container.UpdateVerifying {
				// The client goes away and stops reading.
				cancel()
				return
			}
		}
	}()

	updated, err := cs.Update(ctx, container.UpdateSourceDozzle, "", progressCh)
	require.NoError(t, err)
	assert.True(t, updated)

	record, ok := container.Updates.Latest(c.Host, "new1")
	require.True(t, ok, "the update is recorded")
	assert.Equal(t, container.UpdateSourceDozzle, record.Source)
	assert.Equal(t, appID[:12], record.OldID)
}

func multiNetInspect() docker_types.InspectResponse {
	old := appInspect(nil)
	old.HostConfig.NetworkMode = "net_b"
	old.NetworkSettings = &docker_types.NetworkSettings{
		Networks: map[string]*network.EndpointSettings{
			"net_a": {Aliases: []string{"app", "api"}},
			"net_b": {Aliases: []string{"app"}},
			"net_c": {Aliases: []string{"app", "metrics"}},
		},
	}
	return old
}

func TestUpdateContainerMultiNetwork(t *testing.T) {
	cli := newUpdateClient(t, multiNetInspect())
	run := runUpdate(cli)

	require.NoError(t, run.err)
	assert.True(t, run.updated)
	assert.Equal(t, []string{"pulling", "recreating", "verifying", "done"}, run.statuses)
	assert.Equal(t, []string{
		"rename " + appID + " app-dozzle-old-abc000000000",
		"create app",
		"connect new1 net_a",
		"connect new1 net_c",
		"stop " + appID,
		"start new1",
		"remove " + appID,
	}, cli.engine.Calls)

	require.Len(t, cli.engine.Created, 1)
	assert.Len(t, cli.engine.Created[0].NetworkingConfig.EndpointsConfig, 1)
	assert.Contains(t, cli.engine.Created[0].NetworkingConfig.EndpointsConfig, "net_b")
	require.Len(t, cli.engine.Connected, 2)
	assert.Equal(t, "net_a", cli.engine.Connected[0].Network)
	assert.Equal(t, []string{"app", "api"}, cli.engine.Connected[0].Endpoint.Aliases)
	assert.Equal(t, "net_c", cli.engine.Connected[1].Network)
}

func TestUpdateContainerMultiNetworkRollbackOnConnectFailure(t *testing.T) {
	cli := newUpdateClient(t, multiNetInspect())
	cli.engine.NetworkConnectErrFor = map[string]error{"net_c": errors.New("network net_c not found")}
	run := runUpdate(cli)

	require.ErrorContains(t, run.err, "update rolled back")
	require.ErrorContains(t, run.err, "connect network net_c")
	assert.False(t, run.updated)
	assert.Equal(t, []string{"pulling", "recreating", "rolled-back"}, run.statuses)
	assert.Equal(t, []string{
		"rename " + appID + " app-dozzle-old-abc000000000",
		"create app",
		"connect new1 net_a",
		"connect new1 net_c",
		"remove new1",
		"rename " + appID + " app",
	}, cli.engine.Calls)
	require.NotNil(t, run.last.Result)
	assert.True(t, run.last.Result.RolledBack)
	assert.Equal(t, appID[:12], run.last.Result.NewID)
}

// pullHook calls during while an update pulls, and started once the replacement runs.
type pullHook struct {
	*updateClient
	during  func()
	started func(id string)
}

type startHook struct {
	swap.API
	started func(id string)
}

func (s startHook) ContainerStart(ctx context.Context, id string, opts client.ContainerStartOptions) (client.ContainerStartResult, error) {
	result, err := s.API.ContainerStart(ctx, id, opts)
	s.started(id)
	return result, err
}

func (p *pullHook) SwapAPI() swap.API { return startHook{p.updateClient.SwapAPI(), p.started} }

func (p *pullHook) ImagePull(ctx context.Context, ref string) (io.ReadCloser, error) {
	p.during()
	return p.updateClient.ImagePull(ctx, ref)
}

// Two people can update one container at once, in a swarm from two nodes. The second
// swap would find the first one's half-made replacement.
func TestUpdateContainerRunsOnceAtATime(t *testing.T) {
	c := container.Container{ID: appID, Name: "app"}
	hook := &pullHook{updateClient: newUpdateClient(t, appInspect(nil))}
	svc := &Service{client: hook}
	hook.during = func() {
		svc := &Service{client: hook} // what a request from a peer reaches
		_, err := svc.UpdateContainer(t.Context(), c, "", make(chan container.UpdateProgress, 10))
		assert.ErrorIs(t, err, errSwapping)
		assert.ErrorIs(t, svc.RollbackContainer(t.Context(), c, container.RollbackOptions{}, make(chan container.UpdateProgress, 10)), errSwapping)
	}
	replacements := 0
	hook.started = func(id string) {
		replacements++
		err := svc.RollbackContainer(t.Context(), container.Container{ID: id, Name: "app"}, container.RollbackOptions{}, make(chan container.UpdateProgress, 10))
		assert.ErrorIs(t, err, errSwapping, "the replacement is still being checked")
	}
	updated, err := svc.UpdateContainer(t.Context(), c, "", make(chan container.UpdateProgress, 100))
	require.NoError(t, err)
	assert.True(t, updated)
	assert.Equal(t, 1, replacements)

	hook.during = func() {}
	_, err = svc.UpdateContainer(t.Context(), c, "", make(chan container.UpdateProgress, 100))
	assert.NotErrorIs(t, err, errSwapping, "the next one can start once it is done")
}
