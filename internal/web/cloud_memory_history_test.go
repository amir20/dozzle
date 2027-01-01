package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/cloud"
	"github.com/amir20/dozzle/internal/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func memoryHistoryRequest(t *testing.T, h *handler, r *http.Request) memoryHistory {
	t.Helper()
	rr := httptest.NewRecorder()
	h.cloudMemoryHistory(rr, r)
	require.Equal(t, http.StatusOK, rr.Code)
	var body memoryHistory
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
	return body
}

// Cloud answers for the whole instance, so what the caller may not see has to be
// dropped here.
func Test_cloudMemoryHistory_keeps_a_filtered_user_to_their_containers(t *testing.T) {
	h := restrictedHandler(t)
	h.config.Cloud.GetMemoryHistory = func(context.Context, int64, int64, int32) (*cloud.MemoryHistory, error) {
		return &cloud.MemoryHistory{Since: 5, Bucket: 10, Series: map[cloud.MemorySeriesKey][]int64{
			{Host: devContainer.Host, Name: devContainer.Name}:   {1, -1, 3},
			{Host: prodContainer.Host, Name: prodContainer.Name}: {9, 9, 9},
			{Host: devContainer.Host, Name: "long-gone"}:         {7, 7, 7},
		}}, nil
	}
	request := httptest.NewRequest(http.MethodGet, "/api/cloud/metrics/memory", nil)

	body := memoryHistoryRequest(t, h, asRestrictedUser(request))
	assert.Equal(t, map[string][]int64{devContainer.Host + "/" + devContainer.ID: {1, -1, 3}}, body.Containers)
	assert.Equal(t, int64(5), body.Since)

	everyone := request.WithContext(auth.WithUser(context.Background(), auth.User{}))
	assert.Len(t, memoryHistoryRequest(t, h, everyone).Containers, 2)
}

func Test_cloudMemoryHistory_reads_an_older_cloud_as_no_history(t *testing.T) {
	h := restrictedHandler(t)
	h.config.Cloud.GetMemoryHistory = func(context.Context, int64, int64, int32) (*cloud.MemoryHistory, error) {
		return nil, status.Error(codes.Unimplemented, "unknown method")
	}
	body := memoryHistoryRequest(t, h, asRestrictedUser(httptest.NewRequest(http.MethodGet, "/api/cloud/metrics/memory", nil)))
	assert.NotNil(t, body.Containers)
	assert.Empty(t, body.Containers)
}

// The series goes by name, so it also holds what ran under that name before.
func Test_cloudMemoryHistory_hides_an_earlier_namesake_from_a_filtered_user(t *testing.T) {
	h := restrictedHandler(t)
	created := devContainer.Created.UnixMilli()
	h.config.Cloud.GetMemoryHistory = func(context.Context, int64, int64, int32) (*cloud.MemoryHistory, error) {
		return &cloud.MemoryHistory{Since: created - 15, Bucket: 10, Series: map[cloud.MemorySeriesKey][]int64{
			{Host: devContainer.Host, Name: devContainer.Name}: {1, 2, 3, 4},
		}}, nil
	}
	request := httptest.NewRequest(http.MethodGet, "/api/cloud/metrics/memory", nil)
	key := devContainer.Host + "/" + devContainer.ID

	assert.Equal(t, []int64{-1, -1, 3, 4}, memoryHistoryRequest(t, h, asRestrictedUser(request)).Containers[key])

	everyone := request.WithContext(auth.WithUser(context.Background(), auth.User{}))
	assert.Equal(t, []int64{1, 2, 3, 4}, memoryHistoryRequest(t, h, everyone).Containers[key])
}

// Swarm keeps the tasks it replaced, and all of a slot's go by one name. An app adds up
// what its containers have, so the series must not go to each of them.
func Test_cloudMemoryHistory_gives_a_slot_to_its_newest_task(t *testing.T) {
	task := func(id, state string, created int64) container.Container {
		return container.Container{ID: id, Name: "shop_web.1." + id, Host: "one", State: state, Created: time.UnixMilli(created)}
	}
	const a, b, c = "aaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbb", "ccccccccccccccccccccccccc"
	series := []int64{1, 2, 3}
	h := restrictedHandler(t)
	h.config.Cloud.GetMemoryHistory = func(context.Context, int64, int64, int32) (*cloud.MemoryHistory, error) {
		return &cloud.MemoryHistory{Since: 5, Bucket: 10, Series: map[cloud.MemorySeriesKey][]int64{
			{Host: "one", Name: container.StoredName("shop_web.1." + a)}: series,
		}}, nil
	}
	request := httptest.NewRequest(http.MethodGet, "/api/cloud/metrics/memory", nil).WithContext(auth.WithUser(t.Context(), auth.User{}))

	h.hostService = &listedHostService{containers: []container.Container{task(a, "exited", 1), task(b, "running", 2), task(c, "exited", 3)}}
	assert.Equal(t, map[string][]int64{"one/" + b: series}, memoryHistoryRequest(t, h, request).Containers)

	h.hostService = &listedHostService{containers: []container.Container{task(a, "exited", 1), task(c, "exited", 3)}}
	assert.Equal(t, map[string][]int64{"one/" + c: series}, memoryHistoryRequest(t, h, request).Containers)
}

type listedHostService struct {
	HostService
	containers []container.Container
}

func (s *listedHostService) ListAllContainers(container.ContainerLabels) ([]container.Container, []error) {
	return s.containers, nil
}
