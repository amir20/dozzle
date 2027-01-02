//go:build agent_int

package cli

import (
	"bytes"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/amir20/dozzle/proto/cloud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// sent is one kind of data that one Dozzle sent Cloud about one host.
type sent struct{ mode, kind, host string }

// sentCloud is a Dozzle Cloud that notes who sends it what.
type sentCloud struct {
	pb.UnimplementedCloudToolServiceServer
	sent chan sent
}

func (c *sentCloud) ToolStream(stream grpc.BidiStreamingServer[pb.ToolResponse, pb.ToolRequest]) error {
	if err := stream.Send(&pb.ToolRequest{RequestId: "1", Type: &pb.ToolRequest_ListTools{ListTools: &pb.ListToolsRequest{}}}); err != nil {
		return err
	}
	md, _ := metadata.FromIncomingContext(stream.Context())
	mode := strings.Join(md.Get("x-dozzle-mode"), ",")
	for {
		resp, err := stream.Recv()
		if err != nil {
			return err
		}
		for _, line := range resp.GetLogBatch().GetEntries() {
			c.sent <- sent{mode, "logs", line.GetHostId()}
		}
		for _, stat := range resp.GetStatsBatch().GetEntries() {
			c.sent <- sent{mode, "stats", stat.GetHostId()}
		}
	}
}

// Run by `just int-agent`, which starts the container. A server and its agent
// run as real processes, and only the server is linked to Cloud. Each has to
// send the logs and stats of its own host, and nothing of the other's: from
// v11.6.2 to v11.7.0 no agent sent stats.
func TestAgentIntEachSendsItsOwnHost(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "dozzle")
	out, err := exec.Command("go", "build", "-o", bin, "github.com/amir20/dozzle").CombinedOutput()
	require.NoError(t, err, string(out))

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server, cloud := grpc.NewServer(), &sentCloud{sent: make(chan sent, 1024)}
	pb.RegisterCloudToolServiceServer(server, cloud)
	go server.Serve(lis)
	t.Cleanup(server.Stop)

	run := func(name string, env []string, args ...string) {
		home := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Join(home, "data"), 0o755))
		if name == "server" {
			require.NoError(t, os.WriteFile(filepath.Join(home, "data", "cloud.yml"), []byte("apiKey: key\nprefix: key\n"), 0o600))
		}
		var output bytes.Buffer
		cmd := exec.CommandContext(t.Context(), bin, args...)
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) } // lets the agent clean up
		cmd.WaitDelay = 10 * time.Second
		cmd.Dir, cmd.Stdout, cmd.Stderr = home, &output, &output
		cmd.Env = append(os.Environ(), append(env,
			"AGENT_URL=http://"+lis.Addr().String(),
			"DOLIGENCE_URL=http://127.0.0.1:1", // nothing may reach the real Cloud
			"DEV=true",                         // the web assets are not built
			"DOZZLE_NO_ANALYTICS=true",
			"DOZZLE_RELEASE_CHECK_MODE=manual",
			"DOZZLE_HOST_ID="+name+"-host", // both read the same docker daemon
			"DOZZLE_FILTER=name=dozzle-int-hello",
		)...)
		require.NoError(t, cmd.Start())
		t.Cleanup(func() {
			cmd.Wait()
			if t.Failed() {
				t.Logf("%s:\n%s", name, output.String())
			}
		})
	}
	agentAddr := freeAddr(t)
	run("agent", []string{"DOZZLE_AGENT_ADDR=" + agentAddr}, "agent")
	// A server that finds no agent waits 30 seconds to try again.
	require.Eventually(t, func() bool {
		conn, err := net.Dial("tcp", agentAddr)
		if err == nil {
			conn.Close()
		}
		return err == nil
	}, 30*time.Second, 100*time.Millisecond)
	run("server", []string{"DOZZLE_ADDR=" + freeAddr(t), "DOZZLE_REMOTE_AGENT=" + agentAddr})

	want := map[sent]bool{
		{"server", "logs", "server-host"}:  true,
		{"server", "stats", "server-host"}: true,
		{"agent", "logs", "agent-host"}:    true,
		{"agent", "stats", "agent-host"}:   true,
	}
	got := map[sent]bool{}
	timeout := time.After(90 * time.Second) // stats come every 30 seconds
	for {
		select {
		case s := <-cloud.sent:
			if got[s] {
				continue
			}
			got[s] = true
			if len(got) == len(want) {
				// A little longer, for what should not come.
				timeout = time.After(5 * time.Second)
			}
		case <-timeout:
			assert.Equal(t, want, got)
			return
		}
	}
}

func freeAddr(t *testing.T) string {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer lis.Close()
	return lis.Addr().String()
}
