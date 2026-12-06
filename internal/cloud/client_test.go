package cloud

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	pb "github.com/amir20/dozzle/proto/cloud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
)

func TestNewClient_DefaultURL(t *testing.T) {
	t.Setenv("AGENT_URL", "")
	client := NewClient(func() string { return "test-key" }, "test-instance", "test", ToolDeps{EnableActions: true})
	assert.Equal(t, "agent.doligence.dozzle.dev:443", client.target)
}

func TestNewClient_CustomURL(t *testing.T) {
	t.Setenv("AGENT_URL", "https://custom.cloud.dev")
	client := NewClient(func() string { return "test-key" }, "test-instance", "test", ToolDeps{EnableActions: true})
	assert.Equal(t, "custom.cloud.dev:443", client.target)
	assert.False(t, client.plaintext)
}

func TestNewClient_PlaintextURL(t *testing.T) {
	t.Setenv("AGENT_URL", "http://localhost:7008")
	client := NewClient(func() string { return "test-key" }, "test-instance", "test", ToolDeps{EnableActions: true})
	assert.Equal(t, "localhost:7008", client.target)
	assert.True(t, client.plaintext)
}

func TestHandleRequest_ListTools(t *testing.T) {
	client := &Client{
		deps: ToolDeps{EnableActions: true},
	}

	req := &pb.ToolRequest{
		RequestId: "req-1",
		Type: &pb.ToolRequest_ListTools{
			ListTools: &pb.ListToolsRequest{},
		},
	}

	resp := client.handleRequest(context.Background(), req)

	assert.Equal(t, "req-1", resp.RequestId)
	listResp := resp.GetListTools()
	assert.NotNil(t, listResp)
	assert.Len(t, listResp.Tools, 22) // base 11 (incl. list_notifications, retro_scan, inspect_containers) + 3 actions + remove_container + update + rollback + 3 create_*_notification + update/delete_notification
}

func TestHandleRequest_ListTools_ActionsDisabled(t *testing.T) {
	client := &Client{
		deps: ToolDeps{EnableActions: false},
	}

	req := &pb.ToolRequest{
		RequestId: "req-2",
		Type: &pb.ToolRequest_ListTools{
			ListTools: &pb.ListToolsRequest{},
		},
	}

	resp := client.handleRequest(context.Background(), req)

	listResp := resp.GetListTools()
	assert.Len(t, listResp.Tools, 11) // base tools including list_notifications and inspect_containers
}

func TestHandleRequest_CallTool_ListContainers(t *testing.T) {
	mockHost := &MockHostService{}
	mockHost.On("ListAllContainers", container.ContainerLabels(nil)).Return([]container.Container{
		{ID: "abc", Name: "nginx", Image: "nginx:latest", State: "running", Host: "local"},
	}, nil)
	mockHost.On("Hosts").Return([]container.Host{{ID: "local", Name: "my-server"}})

	client := &Client{
		deps: ToolDeps{HostService: mockHost},
	}

	req := &pb.ToolRequest{
		RequestId: "req-3",
		Type: &pb.ToolRequest_CallTool{
			CallTool: &pb.CallToolRequest{
				Name:          "list_running_containers",
				ArgumentsJson: "",
			},
		},
	}

	resp := client.handleRequest(context.Background(), req)

	callResp := resp.GetCallTool()
	assert.True(t, callResp.Success)
	result := callResp.GetListContainers()
	assert.NotNil(t, result)
	assert.Len(t, result.Containers, 1)
	assert.Equal(t, "nginx", result.Containers[0].Name)
}

func TestHandleRequest_CallTool_UnknownTool(t *testing.T) {
	mockHost := &MockHostService{}

	client := &Client{
		deps: ToolDeps{HostService: mockHost},
	}

	req := &pb.ToolRequest{
		RequestId: "req-4",
		Type: &pb.ToolRequest_CallTool{
			CallTool: &pb.CallToolRequest{
				Name:          "nonexistent",
				ArgumentsJson: "",
			},
		},
	}

	resp := client.handleRequest(context.Background(), req)

	callResp := resp.GetCallTool()
	assert.False(t, callResp.Success)
	assert.Contains(t, callResp.Error, "unknown tool")
}

func TestHandleRequest_CallTool_RestartContainer(t *testing.T) {
	mockClient := &MockClientService{}
	mockClient.On("ContainerAction", mock.Anything, mock.Anything, container.Restart).Return(nil)

	cs := container.NewContainerService(mockClient, container.Container{ID: "abc123", Name: "nginx", Host: "local"})

	mockHost := &MockHostService{}
	withResolver(mockHost, container.Container{ID: "abc123", Name: "nginx", Host: "local"})
	mockHost.On("FindContainer", "local", "abc123", container.ContainerLabels(nil)).Return(cs, nil)

	client := &Client{
		deps: ToolDeps{HostService: mockHost, EnableActions: true},
	}

	req := &pb.ToolRequest{
		RequestId: "req-5",
		Type: &pb.ToolRequest_CallTool{
			CallTool: &pb.CallToolRequest{
				Name:          "restart_container",
				ArgumentsJson: `{"container_id": "abc123", "host_id": "local"}`,
			},
		},
	}

	resp := client.handleRequest(context.Background(), req)

	callResp := resp.GetCallTool()
	assert.True(t, callResp.Success)
	mockClient.AssertCalled(t, "ContainerAction", mock.Anything, mock.Anything, container.Restart)
}

func TestRetryDelay(t *testing.T) {
	withRetry := func(code codes.Code, d time.Duration) error {
		st, err := status.New(code, "paused").WithDetails(&errdetails.RetryInfo{RetryDelay: durationpb.New(d)})
		require.NoError(t, err)
		return st.Err()
	}

	delay, ok := retryDelay(withRetry(codes.Unauthenticated, 5*time.Minute))
	assert.True(t, ok)
	assert.Equal(t, 5*time.Minute, delay)

	delay, ok = retryDelay(fmt.Errorf("stream: %w", withRetry(codes.PermissionDenied, time.Minute)))
	assert.True(t, ok, "a wrapped status still carries its hint")
	assert.Equal(t, time.Minute, delay)

	_, ok = retryDelay(status.Error(codes.Unauthenticated, "invalid API key"))
	assert.False(t, ok, "no hint falls back to the defaults")

	_, ok = retryDelay(withRetry(codes.Unauthenticated, 0))
	assert.False(t, ok, "a zero delay is no hint")

	_, ok = retryDelay(errors.New("dial failed"))
	assert.False(t, ok)
}
