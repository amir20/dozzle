package cloud

import (
	"context"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/amir20/dozzle/proto/cloud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// readingCloud reads a stream to its end like Dozzle Cloud does, and reports how
// it ended. It keeps asking for the tool list meanwhile, so the client is always
// busy sending.
type readingCloud struct {
	pb.UnimplementedCloudToolServiceServer
	received atomic.Int64
	ended    chan error
}

func (f *readingCloud) ToolStream(stream grpc.BidiStreamingServer[pb.ToolResponse, pb.ToolRequest]) error {
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			if stream.Send(listToolsRequest()) != nil {
				return
			}
		}
	})
	defer wg.Wait()
	defer close(stop)
	for {
		if _, err := stream.Recv(); err != nil {
			f.ended <- err
			return nil
		}
		f.received.Add(1)
	}
}

// silentCloud keeps asking and never reads an answer or ends the stream.
type silentCloud struct {
	pb.UnimplementedCloudToolServiceServer
}

func (silentCloud) ToolStream(stream grpc.BidiStreamingServer[pb.ToolResponse, pb.ToolRequest]) error {
	for stream.Send(listToolsRequest()) == nil {
	}
	<-stream.Context().Done()
	return nil
}

func listToolsRequest() *pb.ToolRequest {
	return &pb.ToolRequest{RequestId: "1", Type: &pb.ToolRequest_ListTools{ListTools: &pb.ListToolsRequest{}}}
}

// recordingListener keeps what it accepted, so a test can cut the connection.
type recordingListener struct {
	net.Listener
	conns chan net.Conn
}

func (l recordingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.conns <- c
	}
	return c, err
}

func listen(t *testing.T) recordingListener {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { lis.Close() })
	return recordingListener{Listener: lis, conns: make(chan net.Conn, 10)}
}

func serve(t *testing.T, lis net.Listener, cloud pb.CloudToolServiceServer) {
	t.Helper()
	srv := grpc.NewServer()
	pb.RegisterCloudToolServiceServer(srv, cloud)
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)
}

// runClient starts a client the way the server and agent commands do. done is
// closed when Run returns.
func runClient(t *testing.T, target, apiKey string) (c *Client, stop context.CancelFunc, done chan struct{}) {
	t.Helper()
	// The long version makes each tool list big enough to fill a stream nobody reads.
	c = NewClient(func() string { return apiKey }, "test", strings.Repeat("v", 10_000), ToolDeps{})
	c.target, c.plaintext = target, true
	c.SetDeployment(deploymentAgent, "")
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	done = make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx)
	}()
	c.Notify()
	return c, stop, done
}

func requireReturns(t *testing.T, done <-chan struct{}, within time.Duration) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(within):
		require.Failf(t, "Run is still going", "after %s", within)
	}
}

// Cloud warns about a server that went away unless it hears the clean end of the
// stream, so everything done on purpose must send it and a lost connection may not.
func TestOnlyALostConnectionSaysNoGoodbye(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		end     func(c *Client, stop context.CancelFunc, conn net.Conn)
		goodbye bool
		back    bool
	}{
		"stopped":   {func(_ *Client, stop context.CancelFunc, _ net.Conn) { stop() }, true, false},
		"reconnect": {func(c *Client, _ context.CancelFunc, _ net.Conn) { c.Reconnect() }, true, true},
		"linked to another account": {func(c *Client, _ context.CancelFunc, _ net.Conn) {
			c.connMu.Lock()
			c.connAPIKey = "the old key"
			c.connMu.Unlock()
			c.Refresh()
		}, true, true},
		"connection lost": {func(_ *Client, _ context.CancelFunc, conn net.Conn) { conn.Close() }, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lis := listen(t)
			cloud := &readingCloud{ended: make(chan error, 10)}
			serve(t, lis, cloud)
			c, stop, done := runClient(t, lis.Addr().String(), "key")
			require.Eventually(t, func() bool { return cloud.received.Load() > 10 }, 5*time.Second, time.Millisecond)

			tt.end(c, stop, <-lis.conns)

			var err error
			select {
			case err = <-cloud.ended:
			case <-time.After(5 * time.Second):
				require.Fail(t, "the stream never ended on Cloud's side")
			}
			if tt.goodbye {
				assert.Equal(t, io.EOF, err)
			} else {
				assert.Equal(t, codes.Canceled, status.Code(err), "got %v", err)
			}
			if !tt.back {
				requireReturns(t, done, 5*time.Second)
				return
			}
			before := cloud.received.Load()
			require.Eventually(t, func() bool { return cloud.received.Load() > before }, 5*time.Second, time.Millisecond, "must connect again")
		})
	}
}

// Docker kills a container 10 seconds after asking it to stop, so a Cloud that
// does not answer must not hold the process.
func TestStopIsBoundedWhenCloudIsSilent(t *testing.T) {
	t.Parallel()
	lis := listen(t)
	serve(t, lis, silentCloud{})
	_, stop, done := runClient(t, lis.Addr().String(), "key")
	<-lis.conns
	time.Sleep(500 * time.Millisecond) // long enough for a Send to block on flow control

	stop()
	requireReturns(t, done, goodbyeTimeout+time.Second)
}

func TestStopDoesNotWaitWithoutAStream(t *testing.T) {
	t.Parallel()
	for name, apiKey := range map[string]string{"still dialing": "key", "not linked": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lis := listen(t) // connects, but nothing ever speaks gRPC
			if apiKey != "" {
				go lis.Accept()
			}
			_, stop, done := runClient(t, lis.Addr().String(), apiKey)
			if apiKey != "" {
				<-lis.conns
			}
			stop()
			requireReturns(t, done, goodbyeTimeout/2)
		})
	}
}
