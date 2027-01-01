package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/container"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
)

// A link to a replaced container finds its app, but never tells a filtered user
// that an app they cannot see exists.
func Test_containerApp(t *testing.T) {
	prev := container.Apps
	container.Apps = container.OpenAppIndex("")
	t.Cleanup(func() { container.Apps = prev })
	container.Apps.Remember([]container.Container{
		{ID: "olddev", Name: devContainer.Name, Host: "localhost"},
		{ID: "oldprod", Name: prodContainer.Name, Host: "localhost"},
		{ID: "oldgone", Name: "removed-for-good", Host: "localhost"},
	})
	h := restrictedHandler(t)
	router := chi.NewRouter()
	router.Get("/api/containers/{id}/app", h.containerApp)
	get := func(id string, user auth.User) (int, string) {
		req := httptest.NewRequest(http.MethodGet, "/api/containers/"+id+"/app", nil)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req.WithContext(auth.WithUser(context.Background(), user)))
		return rr.Code, rr.Body.String()
	}
	restricted := auth.User{ContainerLabels: devLabels}

	code, body := get("olddev", restricted)
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"app":"localhost/dev-allowed"}`, body)

	code, body = get("oldprod", auth.User{})
	assert.Equal(t, http.StatusOK, code)
	assert.JSONEq(t, `{"app":"localhost/prod-secret"}`, body)

	hiddenCode, hiddenBody := get("oldprod", restricted)
	unknownCode, unknownBody := get("neverseen", restricted)
	assert.Equal(t, http.StatusNotFound, hiddenCode)
	assert.Equal(t, unknownCode, hiddenCode)
	assert.Equal(t, unknownBody, hiddenBody, "a hidden app must answer like one never known")

	code, _ = get("oldgone", auth.User{})
	assert.Equal(t, http.StatusNotFound, code, "an app with no container left has no page to go to")
}

// The app stream carries only containers the caller may see.
func Test_streamAppLogs_respects_user_labels(t *testing.T) {
	h := restrictedHandler(t)
	stream := func(user auth.User) string {
		req := httptest.NewRequest(http.MethodGet, "/api/apps/logs/stream?app=localhost/prod-secret&stdout=true&stderr=true", nil)
		ctx, cancel := context.WithTimeout(auth.WithUser(context.Background(), user), 300*time.Millisecond)
		defer cancel()
		rr := httptest.NewRecorder()
		h.streamAppLogs(rr, req.WithContext(ctx))
		return rr.Body.String()
	}

	assert.Contains(t, stream(auth.User{}), "prod456")
	assert.NotContains(t, stream(auth.User{ContainerLabels: devLabels}), "prod456")
}

// A pod between two crashes is a copy, and its last run says why it crashed.
func Test_streamAppLogs_keeps_a_crashing_pod_and_drops_replaced_ones(t *testing.T) {
	stream := func(state string) string {
		c := container.Container{
			ID: "prod:web-1:web", Name: "web-1", Host: "one", State: state, StartedAt: time.Now(),
			Labels: map[string]string{"@k8s.namespace": "prod", "@k8s.workload.kind": "Deployment", "@k8s.workload.name": "web"},
		}
		h := &handler{hostService: &startingHostService{listed: []container.Container{c}, lines: "why it crashed"}, config: &Config{Base: "/", Authorization: Authorization{Provider: NONE}}}
		req := httptest.NewRequest(http.MethodGet, "/api/apps/logs/stream?app=k8s/prod/web~deployment&stdout=true&stderr=true", nil)
		addLevels := req.URL.Query()
		addAllLogLevels(addLevels)
		req.URL.RawQuery = addLevels.Encode()
		ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		defer cancel()
		rr := httptest.NewRecorder()
		h.streamAppLogs(rr, req.WithContext(ctx))
		return rr.Body.String()
	}
	assert.Contains(t, stream("restarting"), "why it crashed")
	assert.NotContains(t, stream("exited"), "why it crashed")
}
