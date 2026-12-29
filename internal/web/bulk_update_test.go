package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordingClientService plays back a fixed update for each container and
// records the order the updates ran in.
type recordingClientService struct {
	container.ClientService
	mu       sync.Mutex
	order    []string
	fail     map[string]bool
	rollBack map[string]bool
	// failCreate fails the swap before the old container is stopped.
	failCreate map[string]bool
}

func (s *recordingClientService) UpdateContainer(ctx context.Context, c container.Container, _ string, progressCh chan<- container.UpdateProgress) (bool, error) {
	defer close(progressCh)
	s.mu.Lock()
	s.order = append(s.order, c.ID)
	s.mu.Unlock()

	progressCh <- container.UpdateProgress{Status: "pulling", Layer: "a", Current: 5, Total: 10}
	progressCh <- container.UpdateProgress{Status: "pulling", Layer: "b", Current: 10, Total: 10}
	if s.fail[c.ID] {
		progressCh <- container.UpdateProgress{Status: "error", Error: "pull failed"}
		return false, errors.New("pull failed")
	}
	if s.rollBack[c.ID] {
		progressCh <- container.UpdateProgress{Status: "recreating"}
		progressCh <- container.UpdateProgress{Status: "rolled-back", Error: "replacement is unhealthy", Result: &container.UpdateResult{RolledBack: true, OldStopped: true}}
		return false, errors.New("update rolled back: replacement is unhealthy")
	}
	progressCh <- container.UpdateProgress{Status: "recreating"}
	if s.failCreate[c.ID] {
		progressCh <- container.UpdateProgress{Status: "rolled-back", Error: "create replacement: no such network", Result: &container.UpdateResult{RolledBack: true}}
		return false, errors.New("update rolled back: create replacement: no such network")
	}
	progressCh <- container.UpdateProgress{Status: "verifying"}
	progressCh <- container.UpdateProgress{Status: "done", Result: &container.UpdateResult{OldStopped: true}}
	return true, nil
}

func newTestUpdater() *bulkUpdater {
	return &bulkUpdater{watchers: make(map[chan struct{}]struct{})}
}

func waitDone(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("bulk update did not finish")
	}
}

func TestBulkUpdate_SelfRunsLast(t *testing.T) {
	selfID := "aaaaaaaaaaaa0000000000000000000000000000000000000000000000000000"
	prev := setupSelfID
	setupSelfID = func() string { return selfID }
	t.Cleanup(func() { setupSelfID = prev })

	client := &recordingClientService{}
	services := []*container.ContainerService{
		container.NewContainerService(client, container.Container{ID: "aaaaaaaaaaaa", State: "running", Host: "local", Name: "dozzle"}),
		container.NewContainerService(client, container.Container{ID: "bbbbbbbbbbbb", State: "running", Host: "local", Name: "web"}),
		container.NewContainerService(client, container.Container{ID: "cccccccccccc", State: "running", Host: "local", Name: "db"}),
	}

	u := newTestUpdater()
	started, err := u.Start(services, "manual", container.Container{}, "", nil)
	require.NoError(t, err)
	waitDone(t, started.done)

	assert.Equal(t, []string{"bbbbbbbbbbbb", "cccccccccccc", "aaaaaaaaaaaa"}, client.order)

	job, running := u.snapshot(nil)
	assert.False(t, running)
	require.NotNil(t, job.FinishedAt)
	for _, item := range job.Items {
		assert.Equal(t, "done", item.Status, item.Name)
		assert.Equal(t, int64(15), item.Current)
		assert.Equal(t, int64(20), item.Total)
	}
	assert.True(t, job.Items[0].Self)
}

// rejoiningClientService recreates the containers that share a network with the
// one it updates, as a Docker host does, so their old ids are gone afterwards.
type rejoiningClientService struct {
	recordingClientService
	dependents map[string][]string
	gone       map[string]bool
}

func (s *rejoiningClientService) UpdateContainer(ctx context.Context, c container.Container, _ string, progressCh chan<- container.UpdateProgress) (bool, error) {
	s.mu.Lock()
	gone := s.gone[c.ID]
	for _, id := range s.dependents[c.ID] {
		s.gone[id] = true
	}
	s.mu.Unlock()
	if gone {
		defer close(progressCh)
		err := errors.New("inspect failed: No such container: " + c.ID)
		progressCh <- container.UpdateProgress{Status: "error", Error: err.Error()}
		return false, err
	}
	return s.recordingClientService.UpdateContainer(ctx, c, "", progressCh)
}

// Updating a VPN container recreates the ones on its network under new ids, so
// they are updated before it, whether they name it by id or by name.
func TestBulkUpdate_SharedNetworkRunsBeforeItsOwner(t *testing.T) {
	client := &rejoiningClientService{
		dependents: map[string][]string{"bbbbbbbbbbbb": {"cccccccccccc", "eeeeeeeeeeee"}},
		gone:       map[string]bool{},
	}
	services := []*container.ContainerService{
		container.NewContainerService(client, container.Container{ID: "bbbbbbbbbbbb", State: "running", Host: "local", Name: "vpn", NetworkMode: "media_default"}),
		container.NewContainerService(client, container.Container{ID: "cccccccccccc", State: "running", Host: "local", Name: "torrent", NetworkMode: "container:bbbbbbbbbbbb0000000000000000000000000000000000000000000000000000"}),
		container.NewContainerService(client, container.Container{ID: "dddddddddddd", State: "running", Host: "local", Name: "web", NetworkMode: "bridge"}),
		container.NewContainerService(client, container.Container{ID: "eeeeeeeeeeee", State: "running", Host: "local", Name: "indexer", NetworkMode: "container:vpn"}),
	}

	u := newTestUpdater()
	started, err := u.Start(services, "schedule", container.Container{}, "", nil)
	require.NoError(t, err)
	waitDone(t, started.done)

	job, _ := u.snapshot(nil)
	for i, item := range job.Items {
		assert.Equal(t, "done", item.Status, "%s: %s", item.Name, item.Error)
		assert.Equal(t, services[i].Container.ID, item.ID, "the list keeps its order")
	}
	assert.Equal(t, []string{"cccccccccccc", "eeeeeeeeeeee", "bbbbbbbbbbbb", "dddddddddddd"}, client.order)
}

// Updating the container whose network Dozzle runs on restarts Dozzle, which would
// cut off whatever is still being updated, on any host.
func TestBulkUpdate_OwnerOfDozzlesNetworkRunsAfterTheRest(t *testing.T) {
	prev := setupSelfID
	setupSelfID = func() string { return "aaaaaaaaaaaa0000" }
	t.Cleanup(func() { setupSelfID = prev })

	for _, mode := range []string{"container:bbbbbbbbbbbb0000000000000000000000000000000000000000000000000000", "container:vpn"} {
		dozzle := container.Container{ID: "aaaaaaaaaaaa", State: "running", Host: "local", Name: "dozzle", NetworkMode: mode}
		client := &recordingClientService{}
		services := []*container.ContainerService{
			container.NewContainerService(client, dozzle),
			container.NewContainerService(client, container.Container{ID: "bbbbbbbbbbbb", State: "running", Host: "local", Name: "vpn"}),
			container.NewContainerService(client, container.Container{ID: "cccccccccccc", State: "running", Host: "local", Name: "web"}),
			container.NewContainerService(client, container.Container{ID: "dddddddddddd", State: "running", Host: "remote", Name: "vpn"}),
		}

		u := newTestUpdater()
		started, err := u.Start(services, "manual", dozzle, "", nil)
		require.NoError(t, err)
		waitDone(t, started.done)

		assert.ElementsMatch(t, []string{"cccccccccccc", "dddddddddddd"}, client.order[:2])
		assert.Equal(t, []string{"bbbbbbbbbbbb"}, client.order[2:], mode)
	}
}

// Updating the container whose network Dozzle runs on restarts Dozzle, so its own
// update is refused rather than cut off. One that left the old container running
// does not restart it.
func TestBulkUpdate_SelfSkippedWhenItsNetworkIsRecreated(t *testing.T) {
	prev := setupSelfID
	setupSelfID = func() string { return "aaaaaaaaaaaa0000" }
	t.Cleanup(func() { setupSelfID = prev })

	vpn := map[string]bool{"bbbbbbbbbbbb": true}
	for name, tt := range map[string]struct {
		client  *recordingClientService
		updated bool
	}{
		"updated":                          {&recordingClientService{}, false},
		"rolled back after it was stopped": {&recordingClientService{rollBack: vpn}, false},
		"pull failed":                      {&recordingClientService{fail: vpn}, true},
		"failed before it was stopped":     {&recordingClientService{failCreate: vpn}, true},
	} {
		t.Run(name, func(t *testing.T) {
			dozzle := container.Container{ID: "aaaaaaaaaaaa", State: "running", Host: "local", Name: "dozzle", NetworkMode: "container:vpn"}
			u := newTestUpdater()
			started, err := u.Start([]*container.ContainerService{
				container.NewContainerService(tt.client, dozzle),
				container.NewContainerService(tt.client, container.Container{ID: "bbbbbbbbbbbb", State: "running", Host: "local", Name: "vpn"}),
			}, "manual", dozzle, "", nil)
			require.NoError(t, err)
			waitDone(t, started.done)

			job, _ := u.snapshot(nil)
			require.NotNil(t, job.FinishedAt)
			if tt.updated {
				assert.Equal(t, []string{"bbbbbbbbbbbb", "aaaaaaaaaaaa"}, tt.client.order)
				assert.Equal(t, "done", job.Items[0].Status)
				return
			}
			assert.Equal(t, []string{"bbbbbbbbbbbb"}, tt.client.order)
			assert.Equal(t, "error", job.Items[0].Status)
			assert.Contains(t, job.Items[0].Error, "vpn was restarted")
		})
	}
}

func TestBulkUpdate_FailureDoesNotStopTheRest(t *testing.T) {
	client := &recordingClientService{fail: map[string]bool{"bbbbbbbbbbbb": true}}
	services := []*container.ContainerService{
		container.NewContainerService(client, container.Container{ID: "bbbbbbbbbbbb", State: "running", Host: "local", Name: "web"}),
		container.NewContainerService(client, container.Container{ID: "cccccccccccc", State: "running", Host: "local", Name: "db"}),
	}

	u := newTestUpdater()
	started, err := u.Start(services, "manual", container.Container{}, "", nil)
	require.NoError(t, err)
	waitDone(t, started.done)

	job, _ := u.snapshot(nil)
	assert.Equal(t, "error", job.Items[0].Status)
	assert.Equal(t, "pull failed", job.Items[0].Error)
	assert.Equal(t, "done", job.Items[1].Status)
}

// A stopped container is refused without asking its host, and the rest of the
// job still runs.
func TestBulkUpdate_StoppedContainerRefused(t *testing.T) {
	client := &recordingClientService{}
	services := []*container.ContainerService{
		container.NewContainerService(client, container.Container{ID: "bbbbbbbbbbbb", State: "exited", Host: "local", Name: "web"}),
		container.NewContainerService(client, container.Container{ID: "cccccccccccc", State: "running", Host: "local", Name: "db"}),
	}

	u := newTestUpdater()
	started, err := u.Start(services, "manual", container.Container{}, "", nil)
	require.NoError(t, err)
	waitDone(t, started.done)

	job, _ := u.snapshot(nil)
	assert.Equal(t, "error", job.Items[0].Status)
	assert.Equal(t, container.ErrNotRunning.Error(), job.Items[0].Error)
	assert.Equal(t, "done", job.Items[1].Status)
	assert.Equal(t, []string{"cccccccccccc"}, client.order)
}

// A container labelled check is refused without asking its host, and the rest
// of the job still runs.
func TestBulkUpdate_CheckOnlyRefused(t *testing.T) {
	client := &recordingClientService{}
	services := []*container.ContainerService{
		container.NewContainerService(client, container.Container{ID: "bbbbbbbbbbbb", State: "running", Host: "local", Name: "web", Labels: map[string]string{"dev.dozzle.update": "check"}}),
		container.NewContainerService(client, container.Container{ID: "cccccccccccc", State: "running", Host: "local", Name: "db"}),
	}

	u := newTestUpdater()
	started, err := u.Start(services, "manual", container.Container{}, "", nil)
	require.NoError(t, err)
	waitDone(t, started.done)

	job, _ := u.snapshot(nil)
	assert.Equal(t, "error", job.Items[0].Status)
	assert.Equal(t, container.ErrCheckOnly.Error(), job.Items[0].Error)
	assert.Equal(t, "done", job.Items[1].Status)
	assert.Equal(t, []string{"cccccccccccc"}, client.order)
}

// A rolled back container ends the job as rolled back, not failed, with the
// reason the new one was refused.
func TestBulkUpdate_RolledBackStaysRolledBack(t *testing.T) {
	client := &recordingClientService{rollBack: map[string]bool{"bbbbbbbbbbbb": true}}
	services := []*container.ContainerService{
		container.NewContainerService(client, container.Container{ID: "bbbbbbbbbbbb", State: "running", Host: "local", Name: "web"}),
		container.NewContainerService(client, container.Container{ID: "cccccccccccc", State: "running", Host: "local", Name: "db"}),
	}

	u := newTestUpdater()
	started, err := u.Start(services, "schedule", container.Container{}, "", nil)
	require.NoError(t, err)
	waitDone(t, started.done)

	job, _ := u.snapshot(nil)
	assert.Equal(t, "rolled-back", job.Items[0].Status)
	assert.Equal(t, "replacement is unhealthy", job.Items[0].Error)
	assert.Equal(t, "done", job.Items[1].Status)
}

func TestBulkUpdate_SwarmServiceUpdatedOnce(t *testing.T) {
	client := &recordingClientService{}
	labels := map[string]string{"com.docker.swarm.service.id": "svc1"}
	services := []*container.ContainerService{
		container.NewContainerService(client, container.Container{ID: "bbbbbbbbbbbb", State: "running", Host: "node1", Labels: labels}),
		container.NewContainerService(client, container.Container{ID: "cccccccccccc", State: "running", Host: "node2", Labels: labels}),
	}

	u := newTestUpdater()
	started, err := u.Start(services, "manual", container.Container{}, "", nil)
	require.NoError(t, err)
	waitDone(t, started.done)

	assert.Len(t, client.order, 1)
}

func TestBulkUpdate_RejectsOverlap(t *testing.T) {
	block := make(chan struct{})
	client := &blockingClientService{release: block}
	u := newTestUpdater()
	started, err := u.Start([]*container.ContainerService{
		container.NewContainerService(client, container.Container{ID: "bbbbbbbbbbbb", State: "running", Host: "local"}),
	}, "manual", container.Container{}, "", nil)
	require.NoError(t, err)

	_, err = u.Start([]*container.ContainerService{
		container.NewContainerService(client, container.Container{ID: "cccccccccccc", State: "running", Host: "local"}),
	}, "schedule", container.Container{}, "", nil)
	assert.ErrorIs(t, err, errBulkUpdateBusy)

	close(block)
	waitDone(t, started.done)
}

func TestBulkUpdate_SnapshotFiltersHidden(t *testing.T) {
	client := &recordingClientService{}
	u := newTestUpdater()
	started, err := u.Start([]*container.ContainerService{
		container.NewContainerService(client, container.Container{ID: "bbbbbbbbbbbb", State: "running", Host: "local", Name: "web"}),
		container.NewContainerService(client, container.Container{ID: "cccccccccccc", State: "running", Host: "local", Name: "db"}),
	}, "manual", container.Container{}, "", nil)
	require.NoError(t, err)
	waitDone(t, started.done)

	job, _ := u.snapshot(func(_ *bulkUpdateJob, item *bulkUpdateItem) bool { return item.Name == "db" })
	require.Len(t, job.Items, 1)
	assert.Equal(t, "cccccccccccc", job.Items[0].ID)
}

// Dozzle as a swarm service: the drawer lists a replica per node, and the one
// kept after dedupe is rarely this node's. It must still go last.
func TestBulkUpdate_SwarmSelfServiceRunsLast(t *testing.T) {
	selfID := "aaaaaaaaaaaa0000000000000000000000000000000000000000000000000000"
	prev := setupSelfID
	setupSelfID = func() string { return selfID }
	t.Cleanup(func() { setupSelfID = prev })

	client := &recordingClientService{}
	dozzle := map[string]string{container.SwarmServiceIDLabel: "dozzle-svc"}
	services := []*container.ContainerService{
		container.NewContainerService(client, container.Container{ID: "dddddddddddd", State: "running", Host: "node2", Name: "dozzle.2", Labels: dozzle}),
		container.NewContainerService(client, container.Container{ID: "aaaaaaaaaaaa", State: "running", Host: "node1", Name: "dozzle.1", Labels: dozzle}),
		container.NewContainerService(client, container.Container{ID: "bbbbbbbbbbbb", State: "running", Host: "node2", Name: "web"}),
	}

	u := newTestUpdater()
	started, err := u.Start(services, "manual", container.Container{Labels: dozzle}, "", nil)
	require.NoError(t, err)
	waitDone(t, started.done)

	assert.Equal(t, []string{"bbbbbbbbbbbb", "dddddddddddd"}, client.order)
	job, _ := u.snapshot(nil)
	require.Len(t, job.Items, 2)
	assert.True(t, job.Items[0].Self)
}

func TestIsSelfContainer(t *testing.T) {
	prev := setupSelfID
	setupSelfID = func() string { return "aaaaaaaaaaaa0000" }
	t.Cleanup(func() { setupSelfID = prev })

	containers := []container.Container{
		{ID: "aaaaaaaaaaaa", Labels: map[string]string{container.SwarmServiceIDLabel: "svc"}},
		{ID: "bbbbbbbbbbbb", Labels: map[string]string{container.SwarmServiceIDLabel: "other"}},
	}
	dozzle := selfContainer(t.Context(), nil, containers)
	assert.Equal(t, "aaaaaaaaaaaa", dozzle.ID)
	assert.True(t, isSelfContainer(container.Container{ID: "cccccccccccc", Labels: map[string]string{container.SwarmServiceIDLabel: "svc"}}, dozzle))
	assert.False(t, isSelfContainer(containers[1], dozzle))
	assert.False(t, isSelfContainer(container.Container{ID: "cccccccccccc"}, container.Container{}))
}

func TestBulkUpdate_IdleWaitsForRunningJob(t *testing.T) {
	block := make(chan struct{})
	u := newTestUpdater()
	select {
	case <-u.idle():
	default:
		t.Fatal("idle should be closed with no job")
	}

	started, err := u.Start([]*container.ContainerService{
		container.NewContainerService(&blockingClientService{release: block}, container.Container{ID: "bbbbbbbbbbbb", State: "running", Host: "local"}),
	}, "manual", container.Container{}, "", nil)
	require.NoError(t, err)

	idle := u.idle()
	select {
	case <-idle:
		t.Fatal("idle closed while a job runs")
	default:
	}
	close(block)
	waitDone(t, started.done)
	<-idle
}

type blockingClientService struct {
	container.ClientService
	release chan struct{}
}

func (s *blockingClientService) UpdateContainer(ctx context.Context, _ container.Container, _ string, progressCh chan<- container.UpdateProgress) (bool, error) {
	defer close(progressCh)
	<-s.release
	return false, nil
}

func TestStartBulkUpdate_RefusesNonJSONBodies(t *testing.T) {
	h := &handler{config: &Config{Authorization: Authorization{Provider: NONE}}}
	for _, ct := range []string{"text/plain", "application/x-www-form-urlencoded", ""} {
		req := httptest.NewRequest(http.MethodPost, "/api/updates", strings.NewReader(`{"containers":[{"host":"h","id":"c"}]}`))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		rr := httptest.NewRecorder()
		h.startBulkUpdate(rr, req)
		assert.Equal(t, http.StatusUnsupportedMediaType, rr.Code, ct)
	}
}

func TestUpdatable(t *testing.T) {
	swarm := map[string]string{container.SwarmServiceIDLabel: "svc"}
	assert.True(t, container.Updatable(container.Container{State: "running"}))
	assert.True(t, container.Updatable(container.Container{State: "exited"}), "a stopped standalone container can still start on a new image")
	assert.False(t, container.Updatable(container.Container{State: "deleted"}))
	assert.True(t, container.Updatable(container.Container{State: "running", Labels: swarm}))
	assert.False(t, container.Updatable(container.Container{State: "exited", Labels: swarm}), "an exited swarm task was already replaced")
}

// The job a request reports on can be over, and the next one started, before the
// request gets to read it.
func TestBulkUpdater_FollowsItsOwnJob(t *testing.T) {
	u := &bulkUpdater{watchers: make(map[chan struct{}]struct{})}
	service := func(name string) []*container.ContainerService {
		return []*container.ContainerService{container.NewContainerService(&recordingClientService{}, container.Container{ID: name, Name: name, Host: "nas", State: "running"})}
	}
	mine, err := u.Start(service("mine"), "manual", container.Container{}, "amy", nil)
	require.NoError(t, err)
	waitDone(t, mine.done)
	other, err := u.Start(service("other"), "manual", container.Container{}, "bob", nil)
	require.NoError(t, err)
	waitDone(t, other.done)

	job, running := u.follow(mine)
	assert.False(t, running)
	assert.NotNil(t, job.FinishedAt)
	require.Len(t, job.Items, 1)
	assert.Equal(t, "mine", job.Items[0].Name)
}

// In a swarm the caller's stream can be on another node, so the request that starts
// the updates has to report on them itself, up to the end.
func TestStartBulkUpdate_ReportsOnTheRequest(t *testing.T) {
	h := actionFiltersHandler(&projectHosts{client: &recordingActions{}})
	h.config.Authorization.Provider = NONE
	req := httptest.NewRequest(http.MethodPost, "/api/updates", strings.NewReader(`{"containers":[{"host":"nas","id":"aaa"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	rr := httptest.NewRecorder()
	h.startBulkUpdate(rr, req)

	events := strings.Split(strings.TrimSpace(rr.Body.String()), "\n\n")
	last := events[len(events)-1]
	assert.Contains(t, last, "event: bulk-update")
	assert.Contains(t, last, `"name":"a-web"`)
	assert.Contains(t, last, `"finishedAt"`)
}
