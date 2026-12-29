package web

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/docker/swap/swaptest"
	docker_types "github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func mockedClient() *MockedClient {
	mockedClient := new(MockedClient)
	c := container.Container{ID: "123", State: "running"}

	mockedClient.On("FindContainer", mock.Anything, "123").Return(c, nil)
	mockedClient.On("FindContainer", mock.Anything, "456").Return(container.Container{}, errors.New("container not found"))
	mockedClient.On("ContainerActions", mock.Anything, container.Start, c.ID).Return(nil)
	mockedClient.On("ContainerActions", mock.Anything, container.Stop, c.ID).Return(nil)
	mockedClient.On("ContainerActions", mock.Anything, container.Restart, c.ID).Return(nil)
	mockedClient.On("ContainerActions", mock.Anything, container.Start, mock.Anything).Return(errors.New("container not found"))
	mockedClient.On("ContainerActions", mock.Anything, container.ContainerAction("something-else"), c.ID).Return(errors.New("unknown action"))
	mockedClient.On("Host").Return(container.Host{ID: "localhost"})
	mockedClient.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{c}, nil)
	mockedClient.On("ContainerEvents", mock.Anything, mock.Anything).Return(nil)

	return mockedClient
}

func Test_handler_containerActions_stop(t *testing.T) {
	mockedClient := mockedClient()

	handler := createHandler(mockedClient, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
	req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/123/actions/stop", nil)
	require.NoError(t, err, "Request should not return an error.")
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, 204, rr.Code)
}

func Test_handler_containerActions_restart(t *testing.T) {
	mockedClient := mockedClient()

	handler := createHandler(mockedClient, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
	req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/123/actions/restart", nil)
	require.NoError(t, err, "Request should not return an error.")
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, 204, rr.Code)
}

func Test_handler_containerActions_unknown_action(t *testing.T) {
	mockedClient := mockedClient()

	handler := createHandler(mockedClient, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
	req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/123/actions/something-else", nil)
	require.NoError(t, err, "Request should not return an error.")
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, 400, rr.Code)
}

func Test_handler_containerActions_unknown_container(t *testing.T) {
	mockedClient := mockedClient()

	handler := createHandler(mockedClient, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
	req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/456/actions/start", nil)
	require.NoError(t, err, "Request should not return an error.")
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, 404, rr.Code)
}

func Test_handler_containerActions_start(t *testing.T) {
	mockedClient := mockedClient()

	handler := createHandler(mockedClient, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
	req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/123/actions/start", nil)
	require.NoError(t, err, "Request should not return an error.")
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, 204, rr.Code)
}

// actionClient answers actions and updates with err.
type actionClient struct {
	container.ClientService
	err error
}

func (c actionClient) ContainerAction(context.Context, container.Container, container.ContainerAction) error {
	return c.err
}

func (c actionClient) UpdateContainer(_ context.Context, _ container.Container, _ string, progressCh chan<- container.UpdateProgress) (bool, error) {
	close(progressCh)
	return false, c.err
}

// The log names who ran an action, whether it worked, failed or was refused.
func Test_handler_actions_log_user(t *testing.T) {
	setupTestEnv(t, true)
	stubSelfUpdateStart(t, func(context.Context, string, func(container.UpdateProgress)) (bool, error) { return false, nil })

	const (
		stop    = "/api/hosts/nas/containers/123/actions/stop"
		update  = "/api/hosts/nas/containers/123/actions/update"
		prune   = "/api/hosts/nas/prune"
		scale   = "/api/swarm/services/shop_web/scale"
		rollout = "/api/k8s/workloads/default/Deployment/api/restart"
	)
	type fields map[string]any
	boom := errors.New("boom")
	web := []container.Container{{ID: "123", Name: "web", Host: "nas", State: "running"}}
	ok := &fleetHosts{containers: web, client: actionClient{}}
	failing := &fleetHosts{containers: web, client: actionClient{err: boom}}

	cases := []struct {
		message string
		hosts   HostService
		mode    string // "server" when empty
		roles   string // "actions,update" when empty
		path    string
		body    string
		want    fields
	}{
		{message: "container action performed", hosts: ok, path: stop,
			want: fields{"action": "stop", "host": "nas", "container": "web"}},
		{message: "error while trying to perform container action", hosts: failing, path: stop,
			want: fields{"action": "stop", "host": "nas", "container": "web"}},
		{message: "user is not permitted to perform actions on container", hosts: ok, roles: "download", path: stop},

		{message: "container update started", hosts: failing, path: update,
			want: fields{"host": "nas", "container": "web"}},
		{message: "user is not permitted to update containers", hosts: ok, roles: "actions,^update", path: update},
		{message: "bulk update started", hosts: ok, path: "/api/updates", body: `{"containers":[{"host":"nas","id":"123"}]}`},
		{message: "updating dozzle", hosts: ok, path: "/api/update/self"},
		{message: "user is not permitted to update dozzle", hosts: ok, roles: "download", path: "/api/update/self"},

		{message: "host pruned", hosts: &fakePruner{}, path: prune, body: `{"images":true}`,
			want: fields{"host": "nas"}},
		{message: "error while pruning host", hosts: &fakePruner{err: boom}, path: prune, body: `{"images":true}`,
			want: fields{"host": "nas"}},
		{message: "user is not permitted to clean up hosts", hosts: &fakePruner{}, roles: "actions,^cleanup", path: prune, body: `{"images":true}`},

		{message: "service scaled", hosts: &fakeScaler{}, mode: "swarm", path: scale, body: `{"replicas":4}`,
			want: fields{"service": "shop_web", "replicas": 4.0}},
		{message: "error while trying to scale service", hosts: &fakeScaler{err: boom}, mode: "swarm", path: scale, body: `{"replicas":4}`,
			want: fields{"service": "shop_web", "replicas": 4.0}},

		{message: "rollout restart performed", hosts: &fakeRestarter{}, mode: "k8s", path: rollout,
			want: fields{"namespace": "default", "kind": "Deployment", "name": "api"}},
		{message: "error while trying to rollout restart", hosts: &fakeRestarter{err: boom}, mode: "k8s", path: rollout,
			want: fields{"namespace": "default", "kind": "Deployment", "name": "api"}},
	}
	for _, tc := range cases {
		t.Run(tc.message, func(t *testing.T) {
			logs := captureLogs(t)
			config := proxyConfig()
			config.EnableActions = true
			config.Mode = cmp.Or(tc.mode, "server")
			router := createRouter(&handler{
				hostService: tc.hosts,
				content:     fstest.MapFS{"index.html": {Data: []byte("index page")}},
				config:      config,
			})
			doSetup(router, "POST", tc.path, tc.body, "Remote-User", "amir", "Remote-Roles", cmp.Or(tc.roles, "actions,update"))
			<-bulkUpdates.idle()

			line := findLogLine(t, logs.String(), tc.message)
			assert.Equal(t, "amir", line["user"])
			for field, value := range tc.want {
				assert.Equal(t, value, line[field], field)
			}
		})
	}
}

// Without login there is nobody to name, whatever headers the request carries.
func Test_handler_actions_log_no_user_without_login(t *testing.T) {
	logs := captureLogs(t)
	hosts := &fleetHosts{containers: []container.Container{{ID: "123", Name: "web", Host: "nas"}}, client: actionClient{}}
	rr := doSetup(rolloutRouter(hosts, "server"), "POST", "/api/hosts/nas/containers/123/actions/stop", "", "Remote-User", "amir")
	require.Equal(t, http.StatusNoContent, rr.Code)
	assert.NotContains(t, findLogLine(t, logs.String(), "container action performed"), "user")
}

// findLogLine returns the fields of the one log line with that message.
func findLogLine(t *testing.T, output, message string) map[string]any {
	t.Helper()
	for raw := range strings.Lines(output) {
		var line map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &line))
		if line["message"] == message {
			return line
		}
	}
	require.Fail(t, "log line not found", "%q in:\n%s", message, output)
	return nil
}

// A swarm task is refused a start or restart, and the host is never asked: the
// old container would run beside the task swarm already replaced it with
// (#5679). Stop goes through, swarm replaces the task.
func Test_handler_containerActions_swarm_task(t *testing.T) {
	for action, code := range map[string]int{"start": http.StatusConflict, "restart": http.StatusConflict, "stop": http.StatusNoContent} {
		t.Run(action, func(t *testing.T) {
			m := new(MockedClient)
			c := container.Container{ID: "123", State: "running", Labels: map[string]string{container.SwarmServiceIDLabel: "svc1"}}
			m.On("FindContainer", mock.Anything, "123").Return(c, nil)
			m.On("Host").Return(container.Host{ID: "localhost"})
			m.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{c}, nil)
			m.On("ContainerEvents", mock.Anything, mock.Anything).Return(nil)
			m.On("ContainerActions", mock.Anything, container.Stop, c.ID).Return(nil)

			handler := createHandler(m, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
			req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/123/actions/"+action, nil)
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")

			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)
			assert.Equal(t, code, rr.Code)
			if code == http.StatusConflict {
				assert.Contains(t, rr.Body.String(), container.ErrSwarmTask.Error())
			}
			m.AssertNotCalled(t, "ContainerActions", mock.Anything, container.Start, mock.Anything)
			m.AssertNotCalled(t, "ContainerActions", mock.Anything, container.Restart, mock.Anything)
		})
	}
}

func Test_handler_containerUpdate_up_to_date(t *testing.T) {
	mockedClient := mockedClient()

	inspectResp := docker_types.InspectResponse{
		Image: "sha256:current",
		State: &docker_types.State{Running: true, Status: "running"},
		Config: &docker_types.Config{
			Image: "test:v1",
		},
	}
	mockedClient.On("ContainerInspect", mock.Anything, "123").Return(inspectResp, nil)

	pullResp := `{"status":"Already exists","id":"abc123"}` + "\n" +
		`{"status":"Status: Image is up to date for test:v1"}` + "\n"
	mockedClient.On("ImagePull", mock.Anything, "test:v1").Return(io.NopCloser(strings.NewReader(pullResp)), nil)
	// The tag still resolves to what the container runs, so nothing to do.
	mockedClient.On("ImageID", mock.Anything, "test:v1").Return("sha256:current", nil)

	handler := createHandler(mockedClient, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
	req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/123/actions/update", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, 200, rr.Code)
	assert.Contains(t, rr.Body.String(), `"up-to-date"`)
}

func Test_handler_containerUpdate_tag(t *testing.T) {
	mockedClient := new(MockedClient)
	c := container.Container{ID: "123", Image: "test:v1", State: "running"}
	mockedClient.On("FindContainer", mock.Anything, "123").Return(c, nil)
	mockedClient.On("Host").Return(container.Host{ID: "localhost"})
	mockedClient.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{c}, nil)
	mockedClient.On("ContainerEvents", mock.Anything, mock.Anything).Return(nil)
	mockedClient.On("ContainerInspect", mock.Anything, "123").Return(docker_types.InspectResponse{
		Image:  "sha256:current",
		State:  &docker_types.State{Running: true, Status: "running"},
		Config: &docker_types.Config{Image: "test:v1"},
	}, nil)
	mockedClient.On("ImagePull", mock.Anything, "test:v2").Return(io.NopCloser(strings.NewReader("")), errors.New("manifest unknown"))
	handler := createHandler(mockedClient, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})

	for body, want := range map[string]int{`{"tag":"v2"}`: http.StatusOK, `{"tag":"v2 --x"}`: http.StatusBadRequest, `{"tag":`: http.StatusBadRequest} {
		req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/123/actions/update", strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		assert.Equal(t, want, rr.Code, body)
	}
	mockedClient.AssertCalled(t, "ImagePull", mock.Anything, "test:v2")
}

// A failed update is logged as failed, not as completed too (#5662).
func Test_handler_containerUpdate_failed_not_logged_completed(t *testing.T) {
	mockedClient := mockedClient()
	inspectResp := docker_types.InspectResponse{
		Image:  "sha256:current",
		State:  &docker_types.State{Running: true, Status: "running"},
		Config: &docker_types.Config{Image: "test:v1"},
	}
	mockedClient.On("ContainerInspect", mock.Anything, "123").Return(inspectResp, nil)
	mockedClient.On("ImagePull", mock.Anything, "test:v1").Return(io.NopCloser(strings.NewReader("")), errors.New("pull denied"))

	buf := captureLogs(t)

	handler := createHandler(mockedClient, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
	req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/123/actions/update", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(httptest.NewRecorder(), req)

	assert.Contains(t, buf.String(), "container update failed")
	assert.NotContains(t, buf.String(), "container update completed")
}

// A stopped container is refused before the progress stream opens, and the
// host is never asked.
func Test_handler_containerUpdate_stopped(t *testing.T) {
	m := new(MockedClient)
	c := container.Container{ID: "123", State: "exited"}
	m.On("FindContainer", mock.Anything, "123").Return(c, nil)
	m.On("Host").Return(container.Host{ID: "localhost"})
	m.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{c}, nil)
	m.On("ContainerEvents", mock.Anything, mock.Anything).Return(nil)

	handler := createHandler(m, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
	req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/123/actions/update", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusConflict, rr.Code)
	assert.Contains(t, rr.Body.String(), container.ErrNotRunning.Error())
	m.AssertNotCalled(t, "ContainerInspect", mock.Anything, mock.Anything)
	m.AssertNotCalled(t, "ImagePull", mock.Anything, mock.Anything)
}

// A container labelled check is refused before the progress stream opens, and
// the host is never asked.
func Test_handler_containerUpdate_check_only(t *testing.T) {
	m := new(MockedClient)
	c := container.Container{ID: "123", State: "running", Labels: map[string]string{"dev.dozzle.update": "check"}}
	m.On("FindContainer", mock.Anything, "123").Return(c, nil)
	m.On("Host").Return(container.Host{ID: "localhost"})
	m.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{c}, nil)
	m.On("ContainerEvents", mock.Anything, mock.Anything).Return(nil)

	handler := createHandler(m, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
	req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/123/actions/update", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusForbidden, rr.Code)
	assert.Contains(t, rr.Body.String(), container.ErrCheckOnly.Error())
	m.AssertNotCalled(t, "ContainerInspect", mock.Anything, mock.Anything)
	m.AssertNotCalled(t, "ImagePull", mock.Anything, mock.Anything)
}

func Test_handler_containerUpdate_new_image(t *testing.T) {
	m := new(MockedClient)
	c := container.Container{ID: "123", State: "running"}

	m.On("FindContainer", mock.Anything, "123").Return(c, nil)
	m.On("Host").Return(container.Host{ID: "localhost"})
	m.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{c}, nil)
	m.On("ContainerEvents", mock.Anything, mock.Anything).Return(nil)

	inspectResp := docker_types.InspectResponse{
		Name:  "/test-container",
		Image: "sha256:old",
		State: &docker_types.State{Running: true, Status: "running"},
		Config: &docker_types.Config{
			Image: "test:v1",
		},
		HostConfig:      &docker_types.HostConfig{},
		NetworkSettings: &docker_types.NetworkSettings{},
	}
	m.On("ContainerInspect", mock.Anything, "123").Return(inspectResp, nil)

	pullResp := `{"status":"Already exists","id":"abc123"}` + "\n" +
		`{"status":"Status: Downloaded newer image for test:v1"}` + "\n"
	m.On("ImagePull", mock.Anything, "test:v1").Return(io.NopCloser(strings.NewReader(pullResp)), nil)
	m.On("ImageID", mock.Anything, "test:v1").Return("sha256:new", nil)
	m.On("NetworkDependents", mock.Anything, mock.Anything, "test-container").Return(nil, nil)
	swaptest.FastTimings(t)
	m.engine = swaptest.New(inspectResp)
	m.engine.NewIDs = []string{"new-123"}

	handler := createHandler(m, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
	req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/123/actions/update", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, 200, rr.Code)
	assert.Contains(t, rr.Body.String(), `"verifying"`)
	assert.Contains(t, rr.Body.String(), `"done"`)
	assert.Equal(t, "sha256:old", m.engine.Created[0].Config.Labels[container.PreviousImageLabel])
}

// A container joined to the updated one's network namespace by id (compose's
// network_mode: service:x) is cut off when the old one goes, so it is
// recreated pointing at the replacement. #5289
func Test_handler_containerUpdate_rejoins_network_dependents(t *testing.T) {
	const oldID = "1230000000000000000000000000000000000000000000000000000000000000"
	m := new(MockedClient)
	c := container.Container{ID: "123", State: "running"}

	m.On("FindContainer", mock.Anything, "123").Return(c, nil)
	m.On("Host").Return(container.Host{ID: "localhost"})
	m.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{c}, nil)
	m.On("ContainerEvents", mock.Anything, mock.Anything).Return(nil)

	sidecar := docker_types.InspectResponse{
		ID:              oldID,
		Name:            "/sidecar",
		Image:           "sha256:old",
		State:           &docker_types.State{Running: true, Status: "running"},
		Config:          &docker_types.Config{Image: "test:v1"},
		HostConfig:      &docker_types.HostConfig{},
		NetworkSettings: &docker_types.NetworkSettings{},
	}
	m.On("ContainerInspect", mock.Anything, "123").Return(sidecar, nil)
	swaptest.FastTimings(t)
	m.engine = swaptest.New(sidecar)
	m.engine.NewIDs = []string{"new-123"}
	m.On("ContainerInspect", mock.Anything, "app-id").Return(docker_types.InspectResponse{
		ID:         "app-id",
		Name:       "/app",
		Image:      "sha256:app",
		State:      &docker_types.State{Running: true},
		Config:     &docker_types.Config{Image: "app:latest"},
		HostConfig: &docker_types.HostConfig{NetworkMode: "container:" + oldID},
	}, nil)

	pullResp := `{"status":"Status: Downloaded newer image for test:v1"}` + "\n"
	m.On("ImagePull", mock.Anything, "test:v1").Return(io.NopCloser(strings.NewReader(pullResp)), nil)
	m.On("ImageID", mock.Anything, "test:v1").Return("sha256:new", nil)
	m.On("NetworkDependents", mock.Anything, oldID, "sidecar").Return([]string{"app-id"}, nil)

	m.On("ContainerActions", mock.Anything, container.Stop, "app-id").Return(nil)
	m.On("ContainerRemove", mock.Anything, "app-id").Return(nil)
	m.On("ContainerCreate", mock.Anything, mock.MatchedBy(func(i docker_types.InspectResponse) bool {
		return i.HostConfig.NetworkMode == "container:new-123"
	}), "app").Return("new-app", nil)
	m.On("ContainerActions", mock.Anything, container.Start, "new-app").Return(nil)

	handler := createHandler(m, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
	req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/123/actions/update", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, 200, rr.Code)
	assert.Contains(t, rr.Body.String(), `"done"`)
	m.AssertCalled(t, "ContainerActions", mock.Anything, container.Start, "new-app")
}

// A pull that reports nothing new must still recreate when the tag has moved
// on locally, which happens when the image was pulled or built beforehand.
func Test_handler_containerUpdate_recreates_when_image_already_local(t *testing.T) {
	m := new(MockedClient)
	c := container.Container{ID: "123", State: "running"}

	m.On("FindContainer", mock.Anything, "123").Return(c, nil)
	m.On("Host").Return(container.Host{ID: "localhost"})
	m.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{c}, nil)
	m.On("ContainerEvents", mock.Anything, mock.Anything).Return(nil)

	inspectResp := docker_types.InspectResponse{
		Name:  "/test-container",
		Image: "sha256:old",
		State: &docker_types.State{Running: true, Status: "running"},
		Config: &docker_types.Config{
			Image: "test:v1",
		},
		HostConfig:      &docker_types.HostConfig{},
		NetworkSettings: &docker_types.NetworkSettings{},
	}
	m.On("ContainerInspect", mock.Anything, "123").Return(inspectResp, nil)

	// The pull finds nothing to download because the image is already here.
	pullResp := `{"status":"Status: Image is up to date for test:v1"}` + "\n"
	m.On("ImagePull", mock.Anything, "test:v1").Return(io.NopCloser(strings.NewReader(pullResp)), nil)
	// The tag nonetheless points somewhere else than the running container.
	m.On("ImageID", mock.Anything, "test:v1").Return("sha256:new", nil)
	m.On("NetworkDependents", mock.Anything, mock.Anything, "test-container").Return(nil, nil)
	swaptest.FastTimings(t)
	m.engine = swaptest.New(inspectResp)
	m.engine.NewIDs = []string{"new-123"}

	handler := createHandler(m, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
	req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/123/actions/update", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, 200, rr.Code)
	assert.Contains(t, rr.Body.String(), `"done"`)
}

func Test_handler_containerUpdate_not_found(t *testing.T) {
	mockedClient := mockedClient()

	handler := createHandler(mockedClient, nil, Config{Base: "/", EnableActions: true, Authorization: Authorization{Provider: NONE}})
	req, err := http.NewRequest("POST", "/api/hosts/localhost/containers/456/actions/update", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	assert.Equal(t, 404, rr.Code)
}
