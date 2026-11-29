package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	pb "github.com/amir20/dozzle/proto/cloud"
	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type recentCloud struct {
	pb.CloudToolServiceClient
	resp *pb.ListRecentContainersResponse
	err  error
}

func (r recentCloud) ListRecentContainers(context.Context, *pb.ListRecentContainersRequest, ...grpc.CallOption) (*pb.ListRecentContainersResponse, error) {
	return r.resp, r.err
}

type liveList struct {
	containers []container.Container
	errs       []error
}

func (l liveList) ListAllContainers(container.ContainerLabels) ([]container.Container, []error) {
	return l.containers, l.errs
}

func TestSeedRemoved(t *testing.T) {
	cloud := recentCloud{resp: &pb.ListRecentContainersResponse{Containers: []*pb.RecentContainer{
		{HostId: "h", ContainerId: "gone", Name: "worker", Group: "shop", LastLogTsNs: time.Now().UnixNano()},
		{HostId: "h", ContainerId: "here", Name: "db", LastLogTsNs: time.Now().UnixNano()},
	}}}

	// A host that failed to list could hide containers still running: none are seeded,
	// and the attempt is not counted, so the next connect tries again.
	records := container.NewRemovedRecords()
	assert.False(t, seedRemoved(t.Context(), cloud, liveList{errs: []error{errors.New("agent offline")}}, nil, records))
	assert.Empty(t, records.List())

	assert.True(t, seedRemoved(t.Context(), cloud, liveList{containers: []container.Container{{ID: "here", Host: "h", State: "running"}}}, nil, records))
	list := records.List()
	if assert.Len(t, list, 1) {
		assert.Equal(t, "gone", list[0].ID)
		assert.True(t, list[0].FromCloud)
	}

	// A Cloud without the RPC never will have it: done, nothing seeded.
	assert.True(t, seedRemoved(t.Context(), recentCloud{err: status.Error(codes.Unimplemented, "")}, liveList{}, nil, container.NewRemovedRecords()))
	assert.False(t, seedRemoved(t.Context(), recentCloud{err: status.Error(codes.Unavailable, "")}, liveList{}, nil, container.NewRemovedRecords()))
}

// The cursor is nanoseconds, past what a JS number holds exactly: as a JSON number
// the browser rounds it into the page it already has and repeats lines.
func TestSearchLogResultCursorIsAString(t *testing.T) {
	b, err := json.Marshal(SearchLogResult{NextBefore: 1764400000000999999})
	assert.NoError(t, err)
	assert.Contains(t, string(b), `"nextBefore":"1764400000000999999"`)
}
