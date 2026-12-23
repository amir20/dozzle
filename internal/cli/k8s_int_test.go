//go:build k8s_int

package cli

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/cloud"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/k8s"
	"github.com/amir20/dozzle/internal/hostservice"
	pb "github.com/amir20/dozzle/proto/cloud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

// logCloud is a Dozzle Cloud that keeps the log lines it is sent.
type logCloud struct {
	pb.UnimplementedCloudToolServiceServer
	lines chan *pb.LogBatchEntry
}

func (c *logCloud) ToolStream(stream grpc.BidiStreamingServer[pb.ToolResponse, pb.ToolRequest]) error {
	if err := stream.Send(&pb.ToolRequest{RequestId: "1", Type: &pb.ToolRequest_ListTools{ListTools: &pb.ListToolsRequest{}}}); err != nil {
		return err
	}
	for {
		resp, err := stream.Recv()
		if err != nil {
			return err
		}
		for _, line := range resp.GetLogBatch().GetEntries() {
			select {
			case c.lines <- line:
			case <-stream.Context().Done():
				return nil
			}
		}
	}
}

// Run by `just int-k8s`, which starts the cluster and the pod.
func TestK8sIntPodLogsReachCloud(t *testing.T) {
	t.Chdir(t.TempDir()) // the client writes ./data/install-id
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server, received := grpc.NewServer(), &logCloud{lines: make(chan *pb.LogBatchEntry)}
	pb.RegisterCloudToolServiceServer(server, received)
	go server.Serve(lis)
	t.Cleanup(server.Stop)
	t.Setenv("AGENT_URL", "http://"+lis.Addr().String())

	client, err := k8s.NewClient(nil, nil, container.NewHostIDResolver(""))
	require.NoError(t, err)
	manager, err := hostservice.NewK8sClientManager(client, nil)
	require.NoError(t, err)
	hosts := hostservice.NewMultiHostService(manager, 10*time.Second)

	cloudClient := cloud.NewClient(func() string { return "key" }, client.Host().ID, "test", cloud.ToolDeps{
		HostService:       newCloudHostService("k8s", hosts),
		StreamHostService: newStreamHostService("k8s", hosts),
	})
	cloudClient.SetDeployment("k8s", "")
	go cloudClient.Run(t.Context())
	cloudClient.Notify()

	timeout := time.After(time.Minute)
	for {
		select {
		case line := <-received.lines:
			if !strings.Contains(line.GetMessage(), "hello from the pod") {
				continue
			}
			assert.Equal(t, "default:hello:hello", line.GetContainerId())
			assert.Equal(t, "dozzle-int-control-plane", line.GetHostId())
			return
		case <-timeout:
			t.Fatal("no line of the pod reached Cloud")
		}
	}
}
