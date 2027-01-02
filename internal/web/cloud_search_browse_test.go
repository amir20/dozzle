package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/cloud"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/notification"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func browseHandler(t *testing.T, result *cloud.SearchLogResult, err error) (*handler, *[]cloud.SearchLogsQuery) {
	h := restrictedHandler(t)
	calls := &[]cloud.SearchLogsQuery{}
	h.config.Cloud.SearchLogs = func(_ context.Context, q cloud.SearchLogsQuery) (*cloud.SearchLogResult, error) {
		*calls = append(*calls, q)
		return result, err
	}
	h.hostService = &cloudLinkedService{HostService: h.hostService, cc: &notification.CloudConfig{APIKey: "key"}}
	return h, calls
}

func Test_cloudSearchLogs_browse_mode(t *testing.T) {
	h, calls := browseHandler(t, &cloud.SearchLogResult{Hits: []cloud.SearchLogHit{{ContainerID: "gone123", Message: "bye"}}}, nil)

	for _, url := range []string{
		"/api/cloud/search/logs?containerId=gone123&volume=1&regex=1",
		"/api/cloud/search/logs?q=%20%20&containerId=gone123&limit=500&before=42",
		"/api/cloud/search/logs?containerId=gone123&limit=50",
	} {
		rr := httptest.NewRecorder()
		h.cloudSearchLogs(rr, httptest.NewRequest(http.MethodGet, url, nil))
		require.Equal(t, http.StatusOK, rr.Code, url)
	}

	assert.Equal(t, []cloud.SearchLogsQuery{
		{ContainerID: "gone123", Limit: 200},
		{ContainerID: "gone123", Limit: 200, Before: 42},
		{ContainerID: "gone123", Limit: 50},
	}, *calls, "browse mode sends an empty query, pages 200 at a time and never asks for volume or regex")
}

func Test_cloudSearchLogs_browses_several_containers_onwards(t *testing.T) {
	h, calls := browseHandler(t, &cloud.SearchLogResult{NextAfter: 1796600000042000001}, nil)

	rr := httptest.NewRecorder()
	h.cloudSearchLogs(rr, httptest.NewRequest(http.MethodGet, "/api/cloud/search/logs?containerIds=a,b&after=1796600000042000000", nil))
	require.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, []cloud.SearchLogsQuery{{ContainerIDs: []string{"a", "b"}, Limit: 200, After: 1796600000042000000}}, *calls)
	assert.Contains(t, rr.Body.String(), `"nextAfter":"1796600000042000001"`, "nanoseconds are past what a JS number holds")

	rr = httptest.NewRecorder()
	h.cloudSearchLogs(rr, httptest.NewRequest(http.MethodGet, "/api/cloud/search/logs?containerIds="+strings.Repeat("a,", 200)+"a", nil))
	assert.Equal(t, http.StatusBadRequest, rr.Code)
	assert.Len(t, *calls, 1)
}

func Test_cloudSearchLogs_empty_query_needs_a_container(t *testing.T) {
	h, calls := browseHandler(t, &cloud.SearchLogResult{}, nil)

	rr := httptest.NewRecorder()
	h.cloudSearchLogs(rr, httptest.NewRequest(http.MethodGet, "/api/cloud/search/logs?q=", nil))

	assert.Equal(t, http.StatusBadRequest, rr.Code)
	assert.Empty(t, *calls)
}

func Test_cloudSearchLogs_search_limit_still_capped_at_50(t *testing.T) {
	h, calls := browseHandler(t, &cloud.SearchLogResult{}, nil)

	rr := httptest.NewRecorder()
	h.cloudSearchLogs(rr, httptest.NewRequest(http.MethodGet, "/api/cloud/search/logs?q=x&containerId=gone123&limit=500", nil))

	require.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, int32(50), (*calls)[0].Limit)
}

// An older Cloud refuses an empty query; the page must read that as no stored lines.
func Test_cloudSearchLogs_browse_on_older_cloud_is_empty(t *testing.T) {
	h, _ := browseHandler(t, nil, fmt.Errorf("cloud: search: %w", status.Error(codes.InvalidArgument, "missing query")))

	rr := httptest.NewRecorder()
	h.cloudSearchLogs(rr, httptest.NewRequest(http.MethodGet, "/api/cloud/search/logs?containerId=gone123", nil))

	require.Equal(t, http.StatusOK, rr.Code)
	var result cloud.SearchLogResult
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &result))
	assert.Empty(t, result.Hits)
	assert.False(t, result.HasMore)
}

// Browse mode filters like a search: a restricted caller only gets lines from
// containers the store shows them, so a removed one is withheld.
func Test_cloudSearchLogs_browse_respects_user_filter(t *testing.T) {
	h, _ := browseHandler(t, &cloud.SearchLogResult{Hits: []cloud.SearchLogHit{{ContainerID: "prod456", Message: "password=hunter2"}}}, nil)

	rr := httptest.NewRecorder()
	h.cloudSearchLogs(rr, asRestrictedUser(httptest.NewRequest(http.MethodGet, "/api/cloud/search/logs?containerId=prod456", nil)))

	require.Equal(t, http.StatusOK, rr.Code)
	var result cloud.SearchLogResult
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &result))
	assert.Empty(t, result.Hits)
}

// Removed containers ride the events stream, and carry no labels to filter on, so
// a label-restricted user never gets them.
func Test_streamEvents_removed_containers_withheld_from_restricted_users(t *testing.T) {
	prev := container.Removed
	container.Removed = container.NewRemovedRecords()
	t.Cleanup(func() { container.Removed = prev })
	container.Removed.Add(container.RemovedContainer{ID: "prod456", Name: "prod-secret", Host: "localhost", RemovedAt: time.Now()})

	stream := func(user auth.User) string {
		h := restrictedHandler(t)
		ctx, cancel := context.WithCancel(context.Background())
		req := httptest.NewRequest(http.MethodGet, "/api/events/stream", nil).WithContext(auth.WithUser(ctx, user))
		rr := newLockedRecorder()
		done := make(chan struct{})
		go func() {
			defer close(done)
			h.streamEvents(rr, req)
		}()
		waitForInitialEvents(t, rr)
		cancel()
		<-done
		return rr.String()
	}

	assert.NotContains(t, stream(auth.User{ContainerLabels: devLabels}), "removed-containers")
	unfiltered := stream(auth.User{})
	assert.Contains(t, unfiltered, "event: removed-containers")
	assert.Contains(t, unfiltered, "prod-secret")
}

// A page of a log waits for Cloud once, and can be the read that finds the connection closed.
func Test_cloudSearchLogs_browse_waits_longer_than_a_keystroke(t *testing.T) {
	h, _ := browseHandler(t, nil, nil)
	var left time.Duration
	h.config.Cloud.SearchLogs = func(ctx context.Context, _ cloud.SearchLogsQuery) (*cloud.SearchLogResult, error) {
		deadline, _ := ctx.Deadline()
		left = time.Until(deadline)
		return nil, context.DeadlineExceeded
	}
	get := func(query string) int {
		rr := httptest.NewRecorder()
		h.cloudSearchLogs(rr, httptest.NewRequest(http.MethodGet, "/api/cloud/search/logs?"+query, nil))
		return rr.Code
	}
	assert.Equal(t, http.StatusGatewayTimeout, get("containerId=gone123"))
	assert.Greater(t, left, cloudSearchTimeout)
	assert.Equal(t, http.StatusGatewayTimeout, get("q=boom"))
	assert.LessOrEqual(t, left, cloudSearchTimeout)
}
