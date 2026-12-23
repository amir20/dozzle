package agent

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/agent/pb"
	"github.com/amir20/dozzle/types"
	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// droppingAgent refuses every stream, like an agent that is restarting.
type droppingAgent struct {
	pb.AgentServiceClient
	events, stats, started atomic.Int32
}

var errAgentDown = errors.New("agent down")

func (d *droppingAgent) StreamEvents(context.Context, *pb.StreamEventsRequest, ...grpc.CallOption) (grpc.ServerStreamingClient[pb.StreamEventsResponse], error) {
	d.events.Add(1)
	return nil, errAgentDown
}

func (d *droppingAgent) StreamStats(context.Context, *pb.StreamStatsRequest, ...grpc.CallOption) (grpc.ServerStreamingClient[pb.StreamStatsResponse], error) {
	d.stats.Add(1)
	return nil, errAgentDown
}

func (d *droppingAgent) StreamContainerStarted(context.Context, *pb.StreamContainerStartedRequest, ...grpc.CallOption) (grpc.ServerStreamingClient[pb.StreamContainerStartedResponse], error) {
	d.started.Add(1)
	return nil, errAgentDown
}

func droppingService(t *testing.T) (*service, *droppingAgent) {
	conn, err := grpc.NewClient("passthrough:///agent", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	agent := &droppingAgent{}
	return &service{client: &Client{client: agent, conn: conn}, retryMin: time.Millisecond, retryMax: time.Millisecond}, agent
}

// A removed agent's client is closed while long-lived subscribers (Cloud) stay,
// so the retry loop has to end on its own instead of spinning forever.
func TestSubscribeStopsWhenClientIsClosed(t *testing.T) {
	svc, agent := droppingService(t)
	svc.SubscribeEvents(t.Context(), make(chan container.ContainerEvent))

	assert.Eventually(t, func() bool { return agent.events.Load() >= 2 }, 5*time.Second, time.Millisecond)
	svc.client.Close()
	time.Sleep(20 * time.Millisecond)
	events := agent.events.Load()
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, events, agent.events.Load())
}

// An agent that restarts under the same id is never republished, so the service
// has to reopen its own streams or that host goes dark until Dozzle restarts.
func TestSubscribeReopensStreamsAfterTheyEnd(t *testing.T) {
	svc, agent := droppingService(t)

	ctx, cancel := context.WithCancel(t.Context())
	svc.SubscribeEvents(ctx, make(chan container.ContainerEvent))
	svc.SubscribeStats(ctx, make(chan container.ContainerStat))
	svc.SubscribeContainersStarted(ctx, make(chan container.Container))

	assert.Eventually(t, func() bool {
		return agent.events.Load() >= 3 && agent.stats.Load() >= 3 && agent.started.Load() >= 3
	}, 5*time.Second, time.Millisecond)

	cancel()
	time.Sleep(20 * time.Millisecond)
	events := agent.events.Load()
	time.Sleep(20 * time.Millisecond)
	assert.Equal(t, events, agent.events.Load(), "streams must stop once the subscriber is gone")
}

// restartingAgent accepts every events stream and, unless steady, ends it at
// once like an agent that keeps getting recreated. It counts the config it is sent.
type restartingAgent struct {
	pb.AgentServiceClient
	steady       bool
	notif, cloud atomic.Int32
}

type openStream struct {
	grpc.ServerStreamingClient[pb.StreamEventsResponse]
	ctx context.Context
}

func (s openStream) Recv() (*pb.StreamEventsResponse, error) {
	<-s.ctx.Done()
	return nil, s.ctx.Err()
}

type endedStream struct {
	grpc.ServerStreamingClient[pb.StreamEventsResponse]
}

func (endedStream) Recv() (*pb.StreamEventsResponse, error) { return nil, errAgentDown }

func (r *restartingAgent) StreamEvents(ctx context.Context, _ *pb.StreamEventsRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[pb.StreamEventsResponse], error) {
	if r.steady {
		return openStream{ctx: ctx}, nil
	}
	return endedStream{}, nil
}

func (r *restartingAgent) UpdateNotificationConfig(context.Context, *pb.UpdateNotificationConfigRequest, ...grpc.CallOption) (*pb.UpdateNotificationConfigResponse, error) {
	r.notif.Add(1)
	return &pb.UpdateNotificationConfigResponse{}, nil
}

func (r *restartingAgent) UpdateCloudConfig(context.Context, *pb.UpdateCloudConfigRequest, ...grpc.CallOption) (*pb.UpdateCloudConfigResponse, error) {
	r.cloud.Add(1)
	return &pb.UpdateCloudConfigResponse{}, nil
}

// An agent recreated without a persistent /data comes back under the same id
// with no notification rules, so every reconnect has to resend them (#5830).
func TestReconnectResendsPushedConfig(t *testing.T) {
	svc, agent := restartingService(t, false)

	assert.NoError(t, svc.UpdateNotificationConfig(t.Context(), []types.SubscriptionConfig{{ID: 1}}, nil, nil, nil))
	assert.NoError(t, svc.UpdateCloudConfig(t.Context(), nil, nil))
	svc.SubscribeEvents(t.Context(), make(chan container.ContainerEvent))

	assert.Eventually(t, func() bool { return agent.notif.Load() >= 3 && agent.cloud.Load() >= 3 }, 5*time.Second, time.Millisecond,
		"both configs, a cleared cloud config included, go out again on every reconnect")
}

// Every browser tab opens its own events stream, so opening one must not push
// config to the agent: only a stream that dropped and came back does.
func TestNewSubscriberDoesNotResendConfig(t *testing.T) {
	svc, agent := restartingService(t, true)

	assert.NoError(t, svc.UpdateNotificationConfig(t.Context(), []types.SubscriptionConfig{{ID: 1}}, nil, nil, nil))
	for range 3 {
		svc.SubscribeEvents(t.Context(), make(chan container.ContainerEvent))
	}
	time.Sleep(50 * time.Millisecond)
	assert.Equal(t, int32(1), agent.notif.Load())
}

func restartingService(t *testing.T, steady bool) (*service, *restartingAgent) {
	conn, err := grpc.NewClient("passthrough:///agent", grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	agent := &restartingAgent{steady: steady}
	return &service{client: &Client{client: agent, conn: conn}, retryMin: time.Millisecond, retryMax: time.Millisecond}, agent
}
