package cloud

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/notification/dispatcher"
	pb "github.com/amir20/dozzle/proto/cloud"
	"github.com/rs/zerolog/log"
	"golang.org/x/sync/semaphore"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	initialBackoff       = 1 * time.Second
	maxBackoff           = 30 * time.Second
	backoffFactor        = 2
	jitterFraction       = 0.1
	maxConcurrent        = 5
	maxConcurrentStreams = 10
	unauthenticatedPause = 1 * time.Hour
	// A connection must stay up this long before backoff resets, so a cloud that
	// accepts and then drops every stream is not redialed every second.
	stableConnection = 30 * time.Second
	// goodbyeTimeout is how long a stopping or reconnecting client waits for Cloud to end the stream.
	goodbyeTimeout = 1 * time.Second
)

// Client manages the gRPC connection to Dozzle Cloud
type Client struct {
	deps       ToolDeps
	apiKeyFunc func() string
	instanceID string
	installID  string // see installIDPath
	version    string
	// mode and swarmClusterID describe what kind of Dozzle process this is.
	// Cloud cannot infer either — a swarm replica and a standalone server both
	// scope themselves to their own daemon and look identical on the wire — so
	// they travel as connect-time metadata. Both may be empty; cloud treats
	// that as unknown.
	mode           string
	swarmClusterID string
	// removedSeeded is set once Cloud's list of removed containers was read. It is
	// read once a process: every instance reconnects at once after a Cloud
	// deploy, and removals while connected or not are recorded here anyway.
	removedSeeded  atomic.Bool
	streamLogsFunc func() bool
	target         string
	plaintext      bool
	toolSem        *semaphore.Weighted
	streamSem      *semaphore.Weighted
	cachedTools    []*pb.ToolDefinition
	toolsOnce      sync.Once
	startCh        chan struct{}
	activeStreams  sync.Map // requestID -> context.CancelFunc

	connMu        sync.Mutex
	cancelCurrent context.CancelFunc
	// What the live connection was opened with, so Refresh can tell whether
	// the settings it depends on have changed since.
	connAPIKey     string
	connStreamLogs bool

	// updateRecords is where pushed container updates are read from: nil is
	// container.Updates. See update_pusher.go.
	updateRecords *container.UpdateRecords

	// unaryConn / unaryClient are lazily initialized and shared across every
	// Dozzle-initiated unary call (SearchLogs, GetAlerts) so we don't pay the
	// TLS handshake per keystroke or per scroll. Same target / TLS as the main
	// ToolStream conn; per-call identity is supplied via metadata (x-api-key,
	// x-instance-id), so one conn serves all of them.
	unaryConnMu sync.Mutex
	unaryConn   *grpc.ClientConn
	unaryClient pb.CloudToolServiceClient
}

// NewClient creates a new cloud gRPC client.
// apiKeyFunc is called to get the current cloud API key — it may return ""
// if no cloud dispatcher is configured yet, in which case the client waits.
// instanceID is a stable per-process identifier (typically the local host ID)
// sent as `x-instance-id` metadata so the cloud registry can keep multiple
// connections per API key (e.g. one per swarm replica or remote agent).
// version is reported back to the cloud in ListToolsResponse.
func NewClient(apiKeyFunc func() string, instanceID string, version string, deps ToolDeps) *Client {
	cloudURL := os.Getenv("AGENT_URL")
	if cloudURL == "" {
		cloudURL = "https://agent.doligence.dozzle.dev"
	}

	// Support plaintext for local dev (AGENT_URL=http://localhost:7008)
	plaintext := strings.HasPrefix(cloudURL, "http://")

	target := cloudURL
	target = strings.TrimPrefix(target, "https://")
	target = strings.TrimPrefix(target, "http://")
	if !strings.Contains(target, ":") {
		if plaintext {
			target = target + ":80"
		} else {
			target = target + ":443"
		}
	}

	return &Client{
		deps:       deps,
		apiKeyFunc: apiKeyFunc,
		instanceID: instanceID,
		installID:  loadInstallID(installIDPath),
		version:    version,
		target:     target,
		plaintext:  plaintext,
		toolSem:    semaphore.NewWeighted(maxConcurrent),
		streamSem:  semaphore.NewWeighted(maxConcurrentStreams),
		startCh:    make(chan struct{}, 1),
	}
}

// deploymentAgent is the mode a remote agent passes to SetDeployment.
const deploymentAgent = "agent"

// SetDeployment records what kind of Dozzle process this is ("server",
// "swarm", "k8s" or "agent") and, on a swarm node, which swarm it belongs to.
// Sent as connect-time metadata so Dozzle Cloud can tell a hub from the agents
// behind it, and a replicated swarm from one API key reused across deployments.
//
// Optional: a client that never calls this simply reports nothing, which is
// what every Dozzle before this change did.
func (c *Client) SetDeployment(mode, swarmClusterID string) {
	c.mode = mode
	c.swarmClusterID = swarmClusterID
}

// Identity is what this process tells Cloud about itself, by metadata key. The
// same names work as HTTP headers. What is not known is left out.
func (c *Client) Identity() map[string]string {
	id := map[string]string{
		"x-instance-id":             c.instanceID,
		"x-dozzle-mode":             c.mode,
		"x-dozzle-swarm-cluster-id": c.swarmClusterID,
		"x-dozzle-install-id":       c.installID,
	}
	maps.DeleteFunc(id, func(_, v string) bool { return v == "" })
	return id
}

// SetStreamLogsFunc registers a function that reports whether bulk container
// log streaming to cloud is enabled. If unset, the streamer runs by default.
func (c *Client) SetStreamLogsFunc(f func() bool) {
	c.streamLogsFunc = f
}

// Notify signals the client to attempt a connection. Safe to call multiple times.
// Use this when a cloud dispatcher is added or when the status page is viewed.
func (c *Client) Notify() {
	select {
	case c.startCh <- struct{}{}:
	default:
	}
}

// Reconnect drops the current cloud connection (if any), causing the Run loop
// to dial again so settings like the log-streaming toggle take effect. The stream
// ends with a goodbye: after an unlink or a link to another account it never
// comes back, and Cloud must not take that for a server that went offline.
func (c *Client) Reconnect() {
	// Queued first so Run redials at once instead of waiting out a grown backoff.
	c.Notify()
	c.connMu.Lock()
	cancel := c.cancelCurrent
	c.connMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Refresh wakes the client like Notify and, when the live connection was opened
// with a different API key or log-streaming setting than the current ones,
// drops it so the next dial picks them up. An unchanged config keeps the
// connection, since agents are re-sent the same config whenever any host joins.
func (c *Client) Refresh() {
	streamLogs := c.streamLogsEnabled()
	apiKey := c.apiKeyFunc()
	c.connMu.Lock()
	cancel := c.cancelCurrent
	changed := apiKey != c.connAPIKey || streamLogs != c.connStreamLogs
	c.connMu.Unlock()
	// A wake-up left queued for a live, unchanged connection would skip the
	// backoff on its next drop, so only queue one when it is needed.
	if cancel == nil || changed {
		c.Notify()
	}
	if cancel != nil && changed {
		cancel()
	}
}

func (c *Client) streamLogsEnabled() bool {
	return c.streamLogsFunc == nil || c.streamLogsFunc()
}

// Run blocks until signaled via Notify(), then connects to the cloud gRPC endpoint
// and processes tool requests. Reconnects automatically on failure.
// Does nothing until Notify() is called — zero overhead for non-cloud users.
// Blocks until ctx is cancelled, then ends a live stream cleanly so Cloud can
// tell a stop from a lost connection, which takes up to goodbyeTimeout.
func (c *Client) Run(ctx context.Context) {
	// Wait for signal to start
	select {
	case <-ctx.Done():
		return
	case <-c.startCh:
	}

	backoff := initialBackoff

	backoffTimer := time.NewTimer(0)
	backoffTimer.Stop()
	defer backoffTimer.Stop()

	for {
		apiKey := c.apiKeyFunc()
		if apiKey == "" {
			// Cloud dispatcher was removed — go back to waiting for signal
			select {
			case <-ctx.Done():
				return
			case <-c.startCh:
			}
			continue
		}

		dialedAt := time.Now()
		wasConnected, err := c.connect(ctx)
		if ctx.Err() != nil {
			return
		}

		if wasConnected && time.Since(dialedAt) >= stableConnection {
			backoff = initialBackoff
		}

		if err != nil {
			// Cloud decides how long to wait when it says so; the cases below are
			// only the defaults for a cloud that doesn't.
			if delay, ok := retryDelay(err); ok {
				log.Warn().Err(err).Dur("retry_after", delay).Msg("cloud rejected connection, retrying when cloud asked")
				// Jitter keeps instances refused together from retrying in lockstep;
				// the floor keeps a bad hint from becoming a tight loop.
				delay = max(delay, initialBackoff)
				backoffTimer.Reset(delay + time.Duration(float64(delay)*jitterFraction*rand.Float64()))
				select {
				case <-ctx.Done():
					return
				case <-backoffTimer.C:
				case <-c.startCh:
					if !backoffTimer.Stop() {
						<-backoffTimer.C
					}
				}
				backoff = initialBackoff
				continue
			}
			if isPermissionDenied(err) {
				log.Debug().Msg("cloud account does not have pro plan, waiting for upgrade")
				select {
				case <-ctx.Done():
					return
				case <-c.startCh:
				}
				backoff = initialBackoff
				continue
			}
			if isUnauthenticated(err) {
				log.Warn().Err(err).Dur("pause", unauthenticatedPause).Msg("invalid API key, pausing before retry")
				backoffTimer.Reset(unauthenticatedPause)
				select {
				case <-ctx.Done():
					return
				case <-backoffTimer.C:
				case <-c.startCh:
					if !backoffTimer.Stop() {
						<-backoffTimer.C
					}
				}
				backoff = initialBackoff
				continue
			}
			log.Warn().Err(err).Dur("backoff", backoff).Msg("cloud connection failed, reconnecting")
		}

		jitter := time.Duration(float64(backoff) * jitterFraction * rand.Float64())
		backoffTimer.Reset(backoff + jitter)
		select {
		case <-ctx.Done():
			return
		case <-backoffTimer.C:
		case <-c.startCh:
			if !backoffTimer.Stop() {
				<-backoffTimer.C
			}
			backoff = initialBackoff
		}

		backoff = min(backoff*backoffFactor, maxBackoff)
	}
}

// connect establishes a gRPC stream to the cloud and processes requests.
// Returns wasConnected=true if the stream was successfully established and
// at least one message was received before disconnecting.
func (c *Client) connect(ctx context.Context) (wasConnected bool, err error) {
	var creds grpc.DialOption
	if c.plaintext {
		creds = grpc.WithTransportCredentials(insecure.NewCredentials())
	} else {
		creds = grpc.WithTransportCredentials(credentials.NewClientTLSFromCert(nil, ""))
	}

	conn, err := grpc.NewClient(c.target, creds, grpc.WithUserAgent(dispatcher.UserAgent),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                30 * time.Second,
			Timeout:             10 * time.Second,
			PermitWithoutStream: true,
		}),
	)
	if err != nil {
		return false, fmt.Errorf("failed to dial cloud: %w", err)
	}
	defer conn.Close()

	client := pb.NewCloudToolServiceClient(conn)

	// Reconnect() and Refresh() cancel ctx for this connection only. Cancelling
	// connCtx looks like a lost connection to Cloud, so ctx only does that until
	// the stream is open; after that a stop goes through goodbye below.
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	connCtx, connCancel := context.WithCancel(context.WithoutCancel(ctx))
	defer connCancel()
	stopDialing := context.AfterFunc(ctx, connCancel)
	defer stopDialing()
	// Key and toggle are read under the lock Refresh compares against, so a
	// change landing at any point before or after is never missed.
	c.connMu.Lock()
	apiKey := c.apiKeyFunc()
	if apiKey == "" {
		c.connMu.Unlock()
		return false, errors.New("cloud config removed while connecting")
	}
	streamLogs := c.streamLogsEnabled()
	c.cancelCurrent = stop
	c.connAPIKey = apiKey
	c.connStreamLogs = streamLogs
	c.connMu.Unlock()
	defer func() {
		c.connMu.Lock()
		c.cancelCurrent = nil
		c.connMu.Unlock()
	}()

	md := metadata.New(c.Identity())
	md.Set("x-api-key", apiKey)
	streamCtx := metadata.NewOutgoingContext(connCtx, md)

	stream, err := client.ToolStream(streamCtx)
	if err != nil {
		return false, fmt.Errorf("failed to open tool stream: %w", err)
	}
	if !stopDialing() {
		return false, ctx.Err()
	}

	log.Debug().Str("target", c.target).Msg("connected to cloud tool service")

	streamLifetime, streamCancel := context.WithCancel(stream.Context())
	var sendMu sync.Mutex
	var wg sync.WaitGroup

	sendResp := func(resp *pb.ToolResponse) error {
		sendMu.Lock()
		defer sendMu.Unlock()
		// Nothing may be sent once goodbye has closed the sending side.
		if err := ctx.Err(); err != nil {
			return err
		}
		return stream.Send(resp)
	}

	// Told to stop: end our side of the stream, which Cloud reads as a clean EOF,
	// and leave the loop below to wait for Cloud to end its own.
	stopGoodbye := context.AfterFunc(ctx, func() {
		// Set first: a Send stuck on a Cloud that stopped reading holds sendMu.
		time.AfterFunc(goodbyeTimeout, connCancel)
		streamCancel()
		sendMu.Lock()
		defer sendMu.Unlock()
		_ = stream.CloseSend()
	})
	defer stopGoodbye()

	// Start the background log streamer if the host service supports it and
	// the user has not opted out via the privacy toggle. Its lifetime is bound
	// to streamLifetime — it shuts down cleanly when this connection drops,
	// and is re-created on reconnect (re-evaluating the toggle each time).
	if !streamLogs {
		log.Debug().Msg("cloud log streaming disabled by user setting; skipping streamer")
	} else if lshs, ok := c.deps.streamHosts().(LogStreamHostService); ok {
		wg.Go(func() {
			// Asked before any reader starts, so each container's first reader
			// can resume where Cloud's stored lines end.
			resume := fetchLogResume(metadata.NewOutgoingContext(streamLifetime, md), client)
			newLogStreamer(lshs, c.deps.Principal.Labels, sendResp, resume).run(streamLifetime)
		})
	} else {
		log.Debug().Msg("host service does not support log streaming; skipping")
	}

	// Removed containers are named from Cloud's list, which outlives a restart. An
	// agent's host is listed by the server it reports to.
	if live, ok := c.deps.HostService.(liveContainers); ok && c.mode != deploymentAgent && !c.removedSeeded.Load() {
		wg.Go(func() {
			if seedRemoved(metadata.NewOutgoingContext(streamLifetime, md), client, live, c.deps.Principal.Labels, container.Removed) {
				c.removedSeeded.Store(true)
			}
		})
	}

	// Removals go to Cloud as they happen, so the list above has them after a restart.
	if c.mode != deploymentAgent {
		wg.Go(func() { pushRemovals(streamLifetime, container.Removed, c.deps.Principal.Labels, sendResp) })
	}

	// Container metrics ride the same connection and the same privacy toggle:
	// a user who opted out of shipping log contents has opted out of shipping
	// their containers' resource usage too.
	if streamLogs {
		if sshs, ok := c.deps.streamHosts().(StatsStreamHostService); ok {
			stats := newStatsStreamer(sshs, c.deps.Principal.Labels, sendResp)
			wg.Go(func() {
				stats.run(streamLifetime)
			})
		} else {
			log.Debug().Msg("host service does not support stats streaming; skipping")
		}
	}

	// Container updates are not log content, so the log-streaming toggle does
	// not apply: which updates may be sent is decided in update_pusher.go. An
	// agent records none (the server that asked for an update records it), so
	// it has nothing to push.
	if c.mode != deploymentAgent {
		records := c.updateRecords
		if records == nil {
			records = container.Updates
		}
		wg.Go(func() {
			pushUpdates(streamLifetime, records, sendResp)
		})
	}

	// Container config is not log content either: what may be sent is decided
	// in config_pusher.go, and secrets never are. Which hosts are sent is
	// ConfigHostService: each agent sends its own, and the server the rest.
	if chs := c.deps.ConfigHostService; chs != nil {
		wg.Go(func() {
			pushConfigs(streamLifetime, chs, c.deps.Principal.Labels, sendResp)
		})
	}

	defer func() {
		// Cancel all active log streams before shutting down
		c.activeStreams.Range(func(key, value any) bool {
			if cancel, ok := value.(context.CancelFunc); ok {
				cancel()
			}
			c.activeStreams.Delete(key)
			return true
		})
		streamCancel()
		wg.Wait()
	}()

	for {
		req, err := stream.Recv()
		if err != nil {
			return wasConnected, fmt.Errorf("stream recv error: %w", err)
		}
		wasConnected = true
		if ctx.Err() != nil {
			continue // stopping: only waiting for Cloud to end the stream
		}

		// Handle cancel stream request
		if cancelReq, ok := req.Type.(*pb.ToolRequest_CancelStream); ok {
			streamReqID := cancelReq.CancelStream.StreamRequestId
			if cancel, loaded := c.activeStreams.LoadAndDelete(streamReqID); loaded {
				if cancelFn, ok := cancel.(context.CancelFunc); ok {
					log.Debug().Str("request_id", streamReqID).Msg("cancelling active stream")
					cancelFn()
				}
			} else {
				log.Warn().Str("request_id", streamReqID).Msg("cancel_stream: no active stream found")
			}
			continue
		}

		// Handle stream_logs specially — long-lived, separate semaphore from tool calls
		if callReq, ok := req.Type.(*pb.ToolRequest_CallTool); ok && callReq.CallTool.Name == "stream_logs" {
			if !c.streamSem.TryAcquire(1) {
				resp := &pb.ToolResponse{
					RequestId: req.RequestId,
					Type: &pb.ToolResponse_CallTool{
						CallTool: &pb.CallToolResponse{
							Success: false,
							Error:   "too many concurrent log streams",
						},
					},
				}
				if err := sendResp(resp); err != nil && ctx.Err() == nil {
					return wasConnected, fmt.Errorf("stream send error: %w", err)
				}
				continue
			}
			logStreamCtx, logStreamCancel := context.WithCancel(streamLifetime)
			c.activeStreams.Store(req.RequestId, logStreamCancel)
			reqID := req.RequestId
			argsJSON := callReq.CallTool.ArgumentsJson
			wg.Go(func() {
				defer func() {
					c.streamSem.Release(1)
					c.activeStreams.Delete(reqID)
					logStreamCancel()
				}()
				log.Debug().Str("request_id", reqID).Msg("starting stream_logs")
				if err := executeStreamLogs(logStreamCtx, reqID, argsJSON, c.deps, sendResp); err != nil {
					if streamLifetime.Err() != nil {
						return
					}
					log.Debug().Err(err).Str("request_id", reqID).Msg("stream_logs ended")
				}
			})
			continue
		}

		// List tools is fast — handle inline. Tool calls queue behind a semaphore
		// so bursts (e.g. the LLM firing 25 remove_container calls at once) run
		// serially enough that Docker doesn't buckle. Acquire blocks inside the
		// goroutine so the recv loop keeps processing cancel_stream requests.
		//
		// Each call gets its own context: bounded by toolCallTimeout, and
		// registered under its request id so a cancel_stream for it ends it.
		// Before this a call ran on the stream's lifetime, so one the cloud had
		// stopped waiting for kept reading — a whole day of a chatty container
		// — and kept its slot, and every later call queued behind it.
		if callReq, ok := req.Type.(*pb.ToolRequest_CallTool); ok {
			callCtx, callCancel := context.WithTimeout(streamLifetime, toolCallTimeout(callReq.CallTool.Name))
			c.activeStreams.Store(req.RequestId, callCancel)
			reqID := req.RequestId
			wg.Go(func() {
				defer func() {
					c.activeStreams.Delete(reqID)
					callCancel()
				}()
				if err := c.toolSem.Acquire(callCtx, 1); err != nil {
					return
				}
				defer c.toolSem.Release(1)
				resp := c.handleRequest(callCtx, req)
				if streamLifetime.Err() != nil || errors.Is(callCtx.Err(), context.Canceled) {
					return // the stream is gone, or the cloud cancelled: nobody is waiting
				}
				if err := sendResp(resp); err != nil {
					log.Debug().Err(err).Msg("failed to send tool response")
				}
			})
		} else {
			resp := c.handleRequest(streamLifetime, req)
			if err := sendResp(resp); err != nil && ctx.Err() == nil {
				return wasConnected, fmt.Errorf("stream send error: %w", err)
			}
		}
	}
}

func (c *Client) handleRequest(ctx context.Context, req *pb.ToolRequest) *pb.ToolResponse {
	resp := &pb.ToolResponse{
		RequestId: req.RequestId,
	}

	switch t := req.Type.(type) {
	case *pb.ToolRequest_ListTools:
		log.Debug().Str("request_id", req.RequestId).Msg("cloud requested tool list")
		resp.Type = &pb.ToolResponse_ListTools{
			ListTools: &pb.ListToolsResponse{
				Tools:   c.tools(),
				Version: c.version,
			},
		}

	case *pb.ToolRequest_CallTool:
		log.Debug().Str("request_id", req.RequestId).Str("tool", t.CallTool.Name).Str("args", t.CallTool.ArgumentsJson).Msg("cloud tool call received")
		callResp := ExecuteTool(ctx, t.CallTool.Name, t.CallTool.ArgumentsJson, c.deps)
		if !callResp.Success {
			log.Debug().Str("error", callResp.Error).Str("request_id", req.RequestId).Str("tool", t.CallTool.Name).Msg("cloud tool call failed")
		} else {
			log.Debug().Str("request_id", req.RequestId).Str("tool", t.CallTool.Name).Msg("cloud tool call completed")
		}
		resp.Type = &pb.ToolResponse_CallTool{
			CallTool: callResp,
		}

	default:
		log.Warn().Msg("received unknown tool request type")
		resp.Type = &pb.ToolResponse_CallTool{
			CallTool: &pb.CallToolResponse{
				Success: false,
				Error:   "unknown request type",
			},
		}
	}

	return resp
}

// toolCallTimeout bounds one unary tool call. retro_scan carries its own
// deadline (at most retroMaxDeadline) and gets a margin past it; everything
// else is interactive and has no business running for minutes.
func toolCallTimeout(name string) time.Duration {
	switch name {
	case toolRetroScan:
		return retroMaxDeadline + 30*time.Second
	case toolUpdateContainer:
		// Pulls the image on this context: a multi-GB image on a slow link
		// takes a long time, and had no bound at all before calls got one.
		// Still cancellable by request id, which is what frees the slot.
		return 30 * time.Minute
	case toolRollbackContainer:
		// Pulls nothing, but the swap waits for the previous image to stay up
		// and, with a healthcheck, healthy, which can take minutes.
		return 10 * time.Minute
	}
	return 2 * time.Minute
}

func (c *Client) tools() []*pb.ToolDefinition {
	c.toolsOnce.Do(func() {
		c.cachedTools = AvailableTools(c.deps)
	})
	return c.cachedTools
}

// retryDelay returns the wait cloud attached to a failed stream as a RetryInfo
// detail, whatever the status code.
func retryDelay(err error) (time.Duration, bool) {
	for e := err; e != nil; e = errors.Unwrap(e) {
		s, ok := status.FromError(e)
		if !ok {
			continue
		}
		for _, d := range s.Details() {
			if ri, ok := d.(*errdetails.RetryInfo); ok && ri.GetRetryDelay() != nil {
				if delay := ri.GetRetryDelay().AsDuration(); delay > 0 {
					return delay, true
				}
			}
		}
		return 0, false
	}
	return 0, false
}

func isPermissionDenied(err error) bool {
	return hasGRPCCode(err, codes.PermissionDenied)
}

func isUnauthenticated(err error) bool {
	return hasGRPCCode(err, codes.Unauthenticated)
}

func hasGRPCCode(err error, code codes.Code) bool {
	for e := err; e != nil; e = errors.Unwrap(e) {
		if s, ok := status.FromError(e); ok && s.Code() == code {
			return true
		}
	}
	return false
}
