package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/cloud"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/notification"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func removedRequest(t *testing.T, h *handler, r *http.Request) (int, cloud.RemovedPage) {
	t.Helper()
	rr := httptest.NewRecorder()
	h.cloudRemoved(rr, r)
	var body cloud.RemovedPage
	if rr.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
	}
	return rr.Code, body
}

func gone(id, name string) container.RemovedContainer {
	return container.FromCloud(id, name, "localhost", "alpine", "", time.Now().Add(-48*time.Hour), nil, false, time.Time{}, time.Time{})
}

// The page passes the narrowing through, excludes every container still here,
// drops one Cloud listed anyway, and marks one a running namesake took over.
func Test_cloudRemoved_page(t *testing.T) {
	h := restrictedHandler(t)
	h.hostService = &cloudLinkedService{HostService: h.hostService, cc: &notification.CloudConfig{APIKey: "key"}}
	var got cloud.RemovedQuery
	h.config.Cloud.ListRemoved = func(_ context.Context, q cloud.RemovedQuery) (*cloud.RemovedPage, error) {
		got = q
		return &cloud.RemovedPage{
			Containers: []container.RemovedContainer{gone("old-dev", "dev-allowed"), gone("dev123", "dev-allowed"), gone("batch1", "batch")},
			Total:      7, NextBefore: 42, WindowNs: int64(14 * 24 * time.Hour),
		}, nil
	}

	code, body := removedRequest(t, h, httptest.NewRequest(http.MethodGet, "/api/cloud/containers/removed?name=dev-allowed&limit=500&before=99", nil))
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "dev-allowed", got.Name)
	assert.Equal(t, int32(removedPageLimit), got.Limit)
	assert.Equal(t, int64(99), got.Before)
	assert.ElementsMatch(t, []string{"dev123", "prod456"}, got.Exclude)

	require.Len(t, body.Containers, 2)
	assert.Equal(t, "old-dev", body.Containers[0].ID)
	assert.True(t, body.Containers[0].Replaced, "a running dev-allowed took its place")
	assert.False(t, body.Containers[1].Replaced)
	assert.Equal(t, 7, body.Total)
	assert.Equal(t, int64(42), body.NextBefore)
}

// A filtered user, a Cloud without paging and one without the RPC all get an
// empty page, never an error the menu would have to show.
func Test_cloudRemoved_empty(t *testing.T) {
	h := restrictedHandler(t)
	h.hostService = &cloudLinkedService{HostService: h.hostService, cc: &notification.CloudConfig{APIKey: "key"}}
	called := false
	h.config.Cloud.ListRemoved = func(context.Context, cloud.RemovedQuery) (*cloud.RemovedPage, error) {
		called = true
		return &cloud.RemovedPage{Containers: []container.RemovedContainer{gone("x", "x")}}, nil
	}
	req := func() *http.Request { return httptest.NewRequest(http.MethodGet, "/api/cloud/containers/removed", nil) }

	code, body := removedRequest(t, h, asRestrictedUser(req()))
	assert.Equal(t, http.StatusOK, code)
	assert.Empty(t, body.Containers)
	assert.False(t, called, "a filtered user never reaches Cloud")

	code, body = removedRequest(t, h, req())
	assert.Equal(t, http.StatusOK, code)
	assert.Empty(t, body.Containers, "no window: an older Cloud's unpaged list")

	h.config.Cloud.ListRemoved = func(context.Context, cloud.RemovedQuery) (*cloud.RemovedPage, error) {
		return nil, status.Error(codes.Unimplemented, "")
	}
	code, body = removedRequest(t, h, req())
	assert.Equal(t, http.StatusOK, code)
	assert.Empty(t, body.Containers)
}
