package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/notification"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A developer who reads the logs of projects a and b but may only act on a.
// Containers of project c stay hidden from them.
var (
	projectA = container.Container{ID: "aaa", Name: "a-web", Host: "nas", State: "running", Labels: map[string]string{"com.docker.compose.project": "a"}}
	projectB = container.Container{ID: "bbb", Name: "b-web", Host: "nas", State: "running", Labels: map[string]string{"com.docker.compose.project": "b"}}
	projectC = container.Container{ID: "ccc", Name: "c-web", Host: "nas", State: "running", Labels: map[string]string{"com.docker.compose.project": "c"}}

	filterAB = container.ContainerLabels{"label": {"com.docker.compose.project=a", "com.docker.compose.project=b"}}
	actionsA = container.ContainerLabels{"label": {"com.docker.compose.project=a"}}

	devWithActionFilters    = auth.User{Username: "dev", Roles: auth.ParseRole("actions"), ContainerLabels: filterAB, ActionLabels: actionsA}
	devWithoutActionFilters = auth.User{Username: "dev", Roles: auth.ParseRole("actions"), ContainerLabels: filterAB}
	// No filter, every role: an admin in every way except action_filters.
	adminWithActionFilters = auth.User{Username: "ops", Roles: auth.All, ActionLabels: actionsA}
)

// projectHosts finds and lists containers through a label filter, as the store does.
type projectHosts struct {
	HostService
	client *recordingActions
}

func (h *projectHosts) Hosts() []container.Host { return []container.Host{{ID: "nas", Name: "nas"}} }

func (h *projectHosts) CloudConfig() *notification.CloudConfig { return nil }

func (h *projectHosts) ListAllContainers(labels container.ContainerLabels) ([]container.Container, []error) {
	var out []container.Container
	for _, c := range []container.Container{projectA, projectB, projectC} {
		if container.MatchesLabelFilter(c.Labels, labels) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (h *projectHosts) FindContainer(host string, id string, labels container.ContainerLabels) (*container.ContainerService, error) {
	containers, _ := h.ListAllContainers(labels)
	for _, c := range containers {
		if c.Host == host && c.ID == id {
			return container.NewContainerService(h.client, c), nil
		}
	}
	return nil, container.ErrContainerNotFound
}

// recordingActions records every action and update that reached a host.
type recordingActions struct {
	container.ClientService
	mu    sync.Mutex
	acted []string
}

func (c *recordingActions) ContainerAction(_ context.Context, ct container.Container, action container.ContainerAction) error {
	c.record(string(action) + " " + ct.Name)
	return nil
}

func (c *recordingActions) UpdateContainer(_ context.Context, ct container.Container, _ string, progressCh chan<- container.UpdateProgress) (bool, error) {
	close(progressCh)
	c.record("update " + ct.Name)
	return true, nil
}

func (c *recordingActions) record(s string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.acted = append(c.acted, s)
}

func (c *recordingActions) done() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.acted...)
}

func actionFiltersHandler(hosts HostService) *handler {
	return &handler{
		hostService: hosts,
		content:     fstest.MapFS{"index.html": {Data: []byte(`<script type="application/json" id="config__json">{{ marshal .Config }}</script>`)}},
		config:      &Config{Base: "/", Mode: "server", EnableActions: true, Authorization: Authorization{Provider: SIMPLE}},
	}
}

// serveAs calls handle as user, with the route's URL params set.
func serveAs(user auth.User, handle http.HandlerFunc, method, body string, params ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	route := chi.NewRouteContext()
	for i := 0; i+1 < len(params); i += 2 {
		route.URLParams.Add(params[i], params[i+1])
	}
	ctx := context.WithValue(auth.WithUser(req.Context(), user), chi.RouteCtxKey, route)
	rr := httptest.NewRecorder()
	handle(rr, req.WithContext(ctx))
	return rr
}

func Test_actionFilters_containerActions(t *testing.T) {
	for _, action := range []string{"start", "stop", "restart", "remove"} {
		t.Run(action, func(t *testing.T) {
			client := &recordingActions{}
			h := actionFiltersHandler(&projectHosts{client: client})
			act := func(user auth.User, c container.Container) int {
				return serveAs(user, h.containerActions, http.MethodPost, "", "host", "nas", "id", c.ID, "action", action).Code
			}

			assert.Equal(t, http.StatusNoContent, act(devWithActionFilters, projectA))
			assert.Equal(t, http.StatusForbidden, act(devWithActionFilters, projectB), "visible, but outside action_filters")
			assert.Equal(t, http.StatusNotFound, act(devWithActionFilters, projectC), "hidden by the filter")
			assert.Equal(t, http.StatusNoContent, act(devWithoutActionFilters, projectB), "without action_filters the filter is the only limit")

			assert.Equal(t, []string{action + " a-web", action + " b-web"}, client.done())
		})
	}
}

func Test_actionFilters_containerUpdate(t *testing.T) {
	client := &recordingActions{}
	h := actionFiltersHandler(&projectHosts{client: client})
	update := func(user auth.User, c container.Container) int {
		return serveAs(user, h.containerUpdate, http.MethodPost, "", "host", "nas", "id", c.ID).Code
	}

	assert.Equal(t, http.StatusForbidden, update(devWithActionFilters, projectB))
	assert.Empty(t, client.done())
	assert.Equal(t, http.StatusOK, update(devWithActionFilters, projectA))
	assert.Equal(t, http.StatusOK, update(devWithoutActionFilters, projectB))
	assert.Equal(t, []string{"update a-web", "update b-web"}, client.done())
}

// A bulk update skips what is outside action_filters, like a container it
// can't find, and runs the rest.
func Test_actionFilters_bulkUpdate(t *testing.T) {
	setupTestEnv(t, true)
	client := &recordingActions{}
	h := actionFiltersHandler(&projectHosts{client: client})
	start := func(user auth.User, ids ...string) int {
		var items []string
		for _, id := range ids {
			items = append(items, `{"host":"nas","id":"`+id+`"}`)
		}
		rr := serveAs(user, h.startBulkUpdate, http.MethodPost, `{"containers":[`+strings.Join(items, ",")+`]}`)
		<-bulkUpdates.idle()
		return rr.Code
	}

	assert.Equal(t, http.StatusNotFound, start(devWithActionFilters, projectB.ID))
	assert.Empty(t, client.done())

	assert.Equal(t, http.StatusAccepted, start(devWithActionFilters, projectA.ID, projectB.ID))
	assert.Equal(t, []string{"update a-web"}, client.done())

	assert.Equal(t, http.StatusAccepted, start(devWithoutActionFilters, projectB.ID))
	assert.Equal(t, []string{"update a-web", "update b-web"}, client.done())
}

// The k8s and swarm host services match the workload or service against the
// action labels (TestWithinActionLabels, TestMultiHostService_ScaleServiceFollowsActionLabels).
// Here the handler must hand them over, along with the filter.
func Test_actionFilters_rolloutRestartAndScale(t *testing.T) {
	restarter := &fakeRestarter{}
	h := actionFiltersHandler(restarter)
	h.config.Mode = "k8s"
	params := []string{"namespace", "default", "kind", "Deployment", "name", "api"}

	assert.Equal(t, http.StatusNoContent, serveAs(devWithActionFilters, h.rolloutRestart, http.MethodPost, "", params...).Code)
	assert.Equal(t, actionsA, restarter.actionLabels)
	assert.Equal(t, http.StatusNoContent, serveAs(devWithoutActionFilters, h.rolloutRestart, http.MethodPost, "", params...).Code)
	assert.Nil(t, restarter.actionLabels)

	scaler := &fakeScaler{}
	h = actionFiltersHandler(scaler)
	h.config.Mode = "swarm"
	assert.Equal(t, http.StatusNoContent, serveAs(devWithActionFilters, h.scaleService, http.MethodPost, `{"replicas":2}`, "name", "shop_web").Code)
	assert.Equal(t, actionsA, scaler.actionLabels)
	assert.Equal(t, http.StatusNoContent, serveAs(devWithoutActionFilters, h.scaleService, http.MethodPost, `{"replicas":2}`, "name", "shop_web").Code)
	assert.Nil(t, scaler.actionLabels)
}

// Cleaning up a host, updating Dozzle and writing setup (whose schedules update
// and prune every container) reach past any filter, so action_filters refuses
// them as a filter does, whatever the roles.
func Test_actionFilters_refuseHostAndInstanceWideActions(t *testing.T) {
	pruner := &fakePruner{}
	h := actionFiltersHandler(pruner)

	assert.Equal(t, http.StatusForbidden, serveAs(adminWithActionFilters, h.pruneHost, http.MethodPost, `{"images":true}`, "host", "nas").Code)
	assert.Equal(t, http.StatusForbidden, serveAs(adminWithActionFilters, h.listReclaimable, http.MethodGet, "", "host", "nas").Code)
	assert.False(t, pruner.called)
	assert.Equal(t, http.StatusForbidden, serveAs(adminWithActionFilters, h.updateSelf, http.MethodPost, "").Code)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	admin := auth.User{Username: "ops", Roles: auth.All}
	assert.True(t, h.setupCanWrite(req.WithContext(auth.WithUser(req.Context(), admin))))
	assert.False(t, h.setupCanWrite(req.WithContext(auth.WithUser(req.Context(), adminWithActionFilters))))
}

// The page gets the action labels to hide buttons with, and no clean up when
// the user is confined by either a label filter or action_filters.
func Test_actionFilters_pageConfig(t *testing.T) {
	renderWithProvider := func(provider AuthProvider, user auth.User) map[string]any {
		t.Helper()
		h := actionFiltersHandler(&projectHosts{client: &recordingActions{}})
		h.config.Authorization.Provider = provider
		rr := serveAs(user, h.executeTemplate, http.MethodGet, "")
		require.Equal(t, http.StatusOK, rr.Code)
		_, inner, ok := strings.Cut(rr.Body.String(), `id="config__json">`)
		require.True(t, ok)
		inner, _, _ = strings.Cut(inner, "</script>")
		var config map[string]any
		require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(inner)), &config))
		return config
	}

	config := renderWithProvider(SIMPLE, devWithActionFilters)
	assert.Equal(t, []any{"com.docker.compose.project=a"}, config["actionLabels"])
	assert.Equal(t, true, config["enableActions"])
	assert.Equal(t, false, config["enableCleanup"])

	config = renderWithProvider(SIMPLE, devWithoutActionFilters)
	assert.NotContains(t, config, "actionLabels")
	assert.Equal(t, true, config["enableActions"])
	assert.Equal(t, false, config["enableCleanup"], "label-filtered user is refused by pruneHost and listReclaimable")

	admin := auth.User{Username: "ops", Roles: auth.All}
	noCleanup := auth.User{Username: "ops", Roles: auth.ParseRole("actions,^cleanup")}
	for _, provider := range []AuthProvider{SIMPLE, OIDC, FORWARD_PROXY} {
		assert.Equal(t, true, renderWithProvider(provider, admin)["enableCleanup"], string(provider))
		assert.Equal(t, false, renderWithProvider(provider, noCleanup)["enableCleanup"], string(provider))
		assert.Equal(t, false, renderWithProvider(provider, devWithoutActionFilters)["enableCleanup"], string(provider))
		assert.Equal(t, false, renderWithProvider(provider, adminWithActionFilters)["enableCleanup"], string(provider))
	}
}
