package agent

import (
	"context"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/agent/pb"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

// emptyAgent answers everything with a reply that has nothing in it, which is valid
// protobuf. The hub used to dereference it on a goroutine nothing recovers.
type emptyAgent struct{ pb.AgentServiceClient }

type emptyStream[T any] struct {
	grpc.ServerStreamingClient[T]
	sent bool
}

func (s *emptyStream[T]) Context() context.Context { return context.Background() }
func (s *emptyStream[T]) Recv() (*T, error) {
	if s.sent {
		return nil, context.Canceled
	}
	s.sent = true
	return new(T), nil
}

func (emptyAgent) HostInfo(context.Context, *pb.HostInfoRequest, ...grpc.CallOption) (*pb.HostInfoResponse, error) {
	return &pb.HostInfoResponse{}, nil
}
func (emptyAgent) FindContainer(context.Context, *pb.FindContainerRequest, ...grpc.CallOption) (*pb.FindContainerResponse, error) {
	return &pb.FindContainerResponse{}, nil
}
func (emptyAgent) StreamLogs(context.Context, *pb.StreamLogsRequest, ...grpc.CallOption) (grpc.ServerStreamingClient[pb.StreamLogsResponse], error) {
	return &emptyStream[pb.StreamLogsResponse]{}, nil
}
func (emptyAgent) StreamStats(context.Context, *pb.StreamStatsRequest, ...grpc.CallOption) (grpc.ServerStreamingClient[pb.StreamStatsResponse], error) {
	return &emptyStream[pb.StreamStatsResponse]{}, nil
}
func (emptyAgent) StreamEvents(context.Context, *pb.StreamEventsRequest, ...grpc.CallOption) (grpc.ServerStreamingClient[pb.StreamEventsResponse], error) {
	return &emptyStream[pb.StreamEventsResponse]{}, nil
}
func (emptyAgent) StreamContainerStarted(context.Context, *pb.StreamContainerStartedRequest, ...grpc.CallOption) (grpc.ServerStreamingClient[pb.StreamContainerStartedResponse], error) {
	return &emptyStream[pb.StreamContainerStartedResponse]{}, nil
}

func TestEmptyAgentRepliesDoNotPanic(t *testing.T) {
	c := &Client{client: emptyAgent{}}
	ctx := context.Background()

	_, err := c.Host(ctx)
	require.Error(t, err)
	_, err = c.FindContainer(ctx, "abc", nil)
	require.ErrorIs(t, err, container.ErrContainerNotFound)
	require.Error(t, c.StreamContainerLogs(ctx, "abc", time.Time{}, container.STDALL, make(chan *container.LogEvent, 1)))
	require.Error(t, c.StreamStats(ctx, make(chan container.ContainerStat, 1)))
	require.Error(t, c.StreamEvents(ctx, make(chan container.ContainerEvent, 1), nil))
	require.Error(t, c.StreamNewContainers(ctx, make(chan container.Container, 1)))
}
