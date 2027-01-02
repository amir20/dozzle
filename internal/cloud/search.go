package cloud

import (
	"context"
	"errors"
	"fmt"
	"time"

	pb "github.com/amir20/dozzle/proto/cloud"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

// SearchLogResult is the JSON-friendly response shape returned to the Dozzle
// web layer. Mirrors the proto SearchLogsResponse but lives in this package
// so callers don't have to import the proto package directly.
type SearchLogResult struct {
	Hits    []SearchLogHit `json:"hits"`
	HasMore bool           `json:"hasMore"`
	// NextBefore is the cursor to pass back as `before` (HTTP) /
	// before_ts_ns (gRPC) to fetch the next older page. 0 when HasMore
	// is false.
	// A string in JSON: nanoseconds since 1970 are past what a JS number holds
	// exactly, and a rounded cursor repeats or skips lines at the page boundary.
	NextBefore int64 `json:"nextBefore,string,omitempty"`
	// NextAfter is the same for a page read onwards, to pass back as `after`.
	NextAfter int64 `json:"nextAfter,string,omitempty"`
	// Volume is how the matches spread over the window, when the caller asked
	// for it and Cloud could answer. StepNs is the bucket width.
	Volume []SearchVolumeBucket `json:"volume,omitempty"`
	StepNs int64                `json:"stepNs,omitempty"`
	// WindowStart is the oldest timestamp (ns) the search reaches, as Cloud
	// decided it. 0 from a Cloud older than the field.
	WindowStart int64 `json:"windowStart,omitempty"`
	// Total counts every match in the window; nil when Cloud did not count.
	Total *int64 `json:"total,omitempty"`
}

// SearchVolumeBucket is the match count at one level inside one time bucket.
type SearchVolumeBucket struct {
	TimestampNs int64  `json:"ts"`
	Level       string `json:"level"`
	Count       int64  `json:"count"`
}

// SearchLogHit is one matched log line, scoped server-side to the connecting
// instance's (user_id, api_key_id) — Cloud derives those from the auth
// metadata, never the request body.
type SearchLogHit struct {
	TimestampNs   int64  `json:"ts"`
	HostID        string `json:"hostId"`
	ContainerID   string `json:"containerId"`
	ContainerName string `json:"containerName"`
	Message       string `json:"message"`
	Stream        string `json:"stream"`
	Level         string `json:"level"`
	// LogID is Dozzle's FNV-32a hash of the original line. Lets the UI
	// build deep-links matching "Copy permalink" output. Omitted when the
	// row predates indexing (older Dozzle clients sent 0).
	LogID uint32 `json:"logId,omitempty"`
}

// ErrNotConfigured is returned when SearchLogs is called but no Cloud API key
// is available (the user hasn't linked Cloud yet). Callers map this to a 503.
var ErrNotConfigured = errors.New("cloud: no API key configured")

// unaryIdleTimeout closes the connection before Cloud's own edge does, at five
// minutes. Otherwise the first read after a break can go out on a dead one.
const unaryIdleTimeout = 4 * time.Minute

// unaryServiceClient returns a (lazily dialed) reusable gRPC client. The
// underlying conn is shared across every Dozzle-initiated unary call so we pay
// the TLS handshake once per process — not once per keystroke or scroll.
func (c *Client) unaryServiceClient() (pb.CloudToolServiceClient, error) {
	c.unaryConnMu.Lock()
	defer c.unaryConnMu.Unlock()
	if c.unaryClient != nil {
		return c.unaryClient, nil
	}
	var creds grpc.DialOption
	if c.plaintext {
		creds = grpc.WithTransportCredentials(insecure.NewCredentials())
	} else {
		creds = grpc.WithTransportCredentials(credentials.NewClientTLSFromCert(nil, ""))
	}
	conn, err := grpc.NewClient(c.target, creds, grpc.WithIdleTimeout(unaryIdleTimeout))
	if err != nil {
		return nil, fmt.Errorf("cloud: dial: %w", err)
	}
	c.unaryConn = conn
	c.unaryClient = pb.NewCloudToolServiceClient(conn)
	return c.unaryClient, nil
}

// SearchLogsQuery is one search, or with no Query one page of the lines stored
// for ContainerID, or for ContainerIDs as one log.
type SearchLogsQuery struct {
	Query        string
	Limit        int32
	HostID       string
	ContainerID  string
	ContainerIDs []string
	// Before is the cursor to page back from; After reads onwards instead.
	Before int64
	After  int64
	Volume bool
	Regex  bool
}

// SearchLogs runs a Cloud-side log search against the existing gRPC service.
// Reuses a long-lived gRPC conn (lazily dialed on first call) so the
// 500ms search timeout isn't burned on a TLS handshake per keystroke.
// Identity (user, instance) is enforced server-side from the authenticated
// metadata; this client passes only the per-request fields below.
func (c *Client) SearchLogs(ctx context.Context, q SearchLogsQuery) (*SearchLogResult, error) {
	apiKey := c.apiKeyFunc()
	if apiKey == "" {
		return nil, ErrNotConfigured
	}

	client, err := c.unaryServiceClient()
	if err != nil {
		return nil, err
	}

	mdPairs := []string{"x-api-key", apiKey}
	if c.instanceID != "" {
		mdPairs = append(mdPairs, "x-instance-id", c.instanceID)
	}
	callCtx := metadata.NewOutgoingContext(ctx, metadata.Pairs(mdPairs...))

	resp, err := client.SearchLogs(callCtx, &pb.SearchLogsRequest{
		Query:         q.Query,
		Limit:         q.Limit,
		HostId:        q.HostID,
		ContainerId:   q.ContainerID,
		ContainerIds:  q.ContainerIDs,
		BeforeTsNs:    q.Before,
		AfterTsNs:     q.After,
		IncludeVolume: q.Volume,
		Regex:         q.Regex,
	})
	if err != nil {
		return nil, fmt.Errorf("cloud: search: %w", err)
	}

	hits := make([]SearchLogHit, 0, len(resp.GetHits()))
	for _, h := range resp.GetHits() {
		hits = append(hits, SearchLogHit{
			TimestampNs:   h.GetTimestampNs(),
			HostID:        h.GetHostId(),
			ContainerID:   h.GetContainerId(),
			ContainerName: h.GetContainerName(),
			Message:       h.GetMessage(),
			Stream:        h.GetStream(),
			Level:         h.GetLevel(),
			LogID:         h.GetLogId(),
		})
	}
	var buckets []SearchVolumeBucket
	if len(resp.GetVolume()) > 0 {
		buckets = make([]SearchVolumeBucket, 0, len(resp.GetVolume()))
		for _, b := range resp.GetVolume() {
			buckets = append(buckets, SearchVolumeBucket{TimestampNs: b.GetTimestampNs(), Level: b.GetLevel(), Count: b.GetCount()})
		}
	}
	return &SearchLogResult{
		Hits:        hits,
		HasMore:     resp.GetHasMore(),
		NextBefore:  resp.GetNextBeforeTsNs(),
		NextAfter:   resp.GetNextAfterTsNs(),
		Volume:      buckets,
		StepNs:      resp.GetStepNs(),
		WindowStart: resp.GetWindowStartNs(),
		Total:       resp.Total,
	}, nil
}
