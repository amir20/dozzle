package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/cloud"
	"github.com/amir20/dozzle/internal/container"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stoppedService answers for one exited container on top of the restricted handler's,
// and says no for any id the mocked engine never had.
type stoppedService struct {
	HostService
	stopped container.Container
}

func (s *stoppedService) FindContainer(host, id string, labels container.ContainerLabels) (*container.ContainerService, error) {
	switch id {
	case s.stopped.ID:
		return &container.ContainerService{Container: s.stopped}, nil
	case devContainer.ID, prodContainer.ID:
		return s.HostService.FindContainer(host, id, labels)
	}
	return nil, errors.New("container not found")
}

func metricsHandler(t *testing.T, stopped container.Container) *handler {
	h := restrictedHandler(t)
	h.hostService = &stoppedService{HostService: h.hostService, stopped: stopped}
	return h
}

type metricsCall struct {
	name, host string
	since, til time.Time
}

func metricsRequest(t *testing.T, h *handler, id string, restricted bool) (int, *metricsCall) {
	t.Helper()
	var call *metricsCall
	h.config.Cloud.GetContainerMetrics = func(_ context.Context, name, host string, sinceNs, untilNs int64, _ int32) (*cloud.MetricResult, error) {
		call = &metricsCall{name, host, time.Unix(0, sinceNs), time.Unix(0, untilNs)}
		return &cloud.MetricResult{}, nil
	}
	router := chi.NewRouter()
	router.Get("/api/cloud/hosts/{host}/containers/{id}/metrics", h.cloudContainerMetrics)
	req := httptest.NewRequest(http.MethodGet, "/api/cloud/hosts/localhost/containers/"+id+"/metrics?window=5m", nil)
	if restricted {
		req = asRestrictedUser(req)
	} else {
		req = req.WithContext(auth.WithUser(context.Background(), auth.User{}))
	}
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	return rr.Code, call
}

// A removed container's page asks for its history like any other, and gets the
// minutes before it stopped under the name it ran as.
func Test_cloudContainerMetrics_removed_container_ends_at_its_stop(t *testing.T) {
	prev := container.Removed
	container.Removed = container.NewRemovedRecords()
	t.Cleanup(func() { container.Removed = prev })
	finished := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	container.Removed.Add(container.RemovedContainer{
		ID: "gone123", Name: "web-dozzle-old-0123456789ab", Host: "localhost",
		FinishedAt: finished, RemovedAt: finished.Add(time.Hour),
	})

	code, call := metricsRequest(t, metricsHandler(t, container.Container{}), "gone123", false)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "web", call.name)
	assert.True(t, call.til.Equal(finished), "ends when it stopped, not when it was removed")
	assert.Equal(t, 5*time.Minute, call.til.Sub(call.since))

	// The record has no labels to check, so a filtered user never reads it.
	code, call = metricsRequest(t, metricsHandler(t, container.Container{}), "gone123", true)
	assert.Equal(t, http.StatusNotFound, code)
	assert.Nil(t, call)
}

func Test_cloudContainerMetrics_stopped_container_ends_at_its_stop(t *testing.T) {
	finished := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	h := metricsHandler(t, container.Container{
		ID: "stop789", Name: "worker", Host: "localhost", State: "exited", FinishedAt: finished,
	})

	code, call := metricsRequest(t, h, "stop789", false)
	require.Equal(t, http.StatusOK, code)
	assert.True(t, call.til.Equal(finished))

	code, call = metricsRequest(t, h, "dev123", false)
	require.Equal(t, http.StatusOK, code)
	assert.WithinDuration(t, time.Now(), call.til, 5*time.Second, "a running one still ends now")
}
