package web

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/hostservice"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeRestarter stands in for MultiHostService, whose RolloutRestart only finds a
// workload in k8s mode.
type fakeRestarter struct {
	HostService
	err          error
	called       string
	actionLabels container.ContainerLabels
}

func (f *fakeRestarter) RolloutRestart(_ context.Context, namespace, kind, name string, _, actionLabels container.ContainerLabels) error {
	f.called = namespace + "/" + kind + "/" + name
	f.actionLabels = actionLabels
	return f.err
}

func rolloutRouter(hostService HostService, mode string) http.Handler {
	var content fs.FS = fstest.MapFS{"index.html": {Data: []byte("index page")}}
	return createRouter(&handler{
		hostService: hostService,
		content:     content,
		config:      &Config{Base: "/", Mode: mode, EnableActions: true, Authorization: Authorization{Provider: NONE}},
	})
}

func postRollout(t *testing.T, router http.Handler) int {
	req, err := http.NewRequest("POST", "/api/k8s/workloads/default/Deployment/api/restart", nil)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	return rr.Code
}

func Test_handler_rolloutRestart(t *testing.T) {
	restarter := &fakeRestarter{}
	assert.Equal(t, http.StatusNoContent, postRollout(t, rolloutRouter(restarter, "k8s")))
	assert.Equal(t, "default/Deployment/api", restarter.called)
}

// A cross-site page can send a body-less POST, but not one marked JSON.
func Test_handler_rolloutRestart_requiresJSON(t *testing.T) {
	restarter := &fakeRestarter{}
	req := httptest.NewRequest("POST", "/api/k8s/workloads/default/Deployment/api/restart", nil)
	rr := httptest.NewRecorder()
	rolloutRouter(restarter, "k8s").ServeHTTP(rr, req)
	assert.Equal(t, http.StatusUnsupportedMediaType, rr.Code)
	assert.Empty(t, restarter.called)
}

func Test_handler_rolloutRestart_errors(t *testing.T) {
	cases := map[string]struct {
		err  error
		code int
	}{
		"hidden by the label filter": {hostservice.ErrWorkloadNotFound, http.StatusNotFound},
		"kind cannot be rolled out":  {fmt.Errorf("CronJob: %w", errors.ErrUnsupported), http.StatusBadRequest},
		"api server failure":         {errors.New("forbidden"), http.StatusInternalServerError},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.code, postRollout(t, rolloutRouter(&fakeRestarter{err: tc.err}, "k8s")))
		})
	}
}

// The route only exists in k8s mode, so server mode never reaches the handler.
func Test_handler_rolloutRestart_notRegisteredOutsideK8s(t *testing.T) {
	restarter := &fakeRestarter{}
	assert.NotEqual(t, http.StatusNoContent, postRollout(t, rolloutRouter(restarter, "server")))
	assert.Empty(t, restarter.called)
}
