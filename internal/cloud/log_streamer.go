package cloud

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amir20/dozzle/internal/container"
	pb "github.com/amir20/dozzle/proto/cloud"
	"github.com/rs/zerolog/log"
)

const cloudMinLevelLabel = "dev.dozzle.cloud.min_level"

// cloudLevelRank ranks canonical log levels by severity. Levels not present
// (e.g. "unknown") rank 0 and always pass through filtering.
var cloudLevelRank = map[string]int{
	"trace": 1,
	"debug": 2,
	"info":  3,
	"warn":  4,
	"error": 5,
	"fatal": 6,
}

// parseMinLevel reads the cloudMinLevelLabel value. rank>0 means filter events
// below that severity. disabled=true means skip the container entirely. valid
// is false when a non-empty value is not a recognised level or "disabled";
// callers should log and ignore the label in that case. An empty value is
// valid and applies no filter.
func parseMinLevel(v string) (rank int, disabled bool, valid bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return 0, false, true
	}
	if v == "disabled" {
		return 0, true, true
	}
	if rank, ok := cloudLevelRank[v]; ok {
		return rank, false, true
	}
	return 0, false, false
}

// LogStreamHostService is the subset of the host service needed by the log
// streamer. MultiHostService satisfies it.
type LogStreamHostService interface {
	ToolHostService
	SubscribeContainersStarted(ctx context.Context, containers chan<- container.Container, filter container.ContainerFilter)
}

const (
	logBatchMaxEntries  = 500
	logBatchMaxBytes    = 256 * 1024
	logBatchFlushPeriod = 1 * time.Second
	logReaderChanBuffer = 128

	// logResumeMaxGap caps how far back a reader resumes, whatever Cloud asks.
	logResumeMaxGap = time.Hour
	// logResumeFetchTimeout bounds the GetLogResume call made on connect.
	logResumeFetchTimeout = 5 * time.Second
)

// logStreamer streams raw container log lines to Dozzle Cloud as unsolicited
// LogBatch ToolResponses. It is created per cloud connection and torn down
// when the connection drops; a new one is started fresh on reconnect.
type logStreamer struct {
	hostService LogStreamHostService
	labels      container.ContainerLabels
	send        func(resp *pb.ToolResponse) error

	mu      sync.Mutex
	readers map[string]context.CancelFunc
	// resume holds Cloud's resume point per readerKey for this connection. An
	// entry is taken by the first reader for that container and then dropped,
	// so a later reader (the container restarted) starts from now.
	resume map[string]time.Time

	wg sync.WaitGroup
}

func newLogStreamer(hostService LogStreamHostService, labels container.ContainerLabels, send func(resp *pb.ToolResponse) error, resume map[string]time.Time) *logStreamer {
	return &logStreamer{
		hostService: hostService,
		labels:      labels,
		send:        send,
		readers:     make(map[string]context.CancelFunc),
		resume:      resume,
	}
}

// fetchLogResume asks Cloud where each container's stream should resume, keyed
// by readerKey. Any error, including Unimplemented from a Cloud that predates
// the RPC, returns nil and every reader starts from now, as before.
func fetchLogResume(ctx context.Context, client pb.CloudToolServiceClient) map[string]time.Time {
	ctx, cancel := context.WithTimeout(ctx, logResumeFetchTimeout)
	defer cancel()
	resp, err := client.GetLogResume(ctx, &pb.GetLogResumeRequest{})
	if err != nil {
		log.Debug().Err(err).Msg("log streamer: no resume points from cloud")
		return nil
	}
	resume := make(map[string]time.Time, len(resp.GetPoints()))
	for _, p := range resp.GetPoints() {
		if p.GetAfterTsNs() > 0 {
			resume[readerKey(p.GetHostId(), p.GetContainerId())] = time.Unix(0, p.GetAfterTsNs())
		}
	}
	return resume
}

// run blocks until ctx is cancelled. It launches readers for all currently
// running containers and subscribes to new-container events to launch readers
// for containers started after connect.
func (ls *logStreamer) run(ctx context.Context) {
	// Subscribe BEFORE snapshotting so we don't miss a container that starts
	// between snapshot and subscribe.
	started := make(chan container.Container, 64)
	ls.hostService.SubscribeContainersStarted(ctx, started, func(_ *container.Container) bool { return true })

	existing, errs := ls.hostService.ListAllContainers(ls.labels)
	for _, err := range errs {
		if err != nil {
			log.Debug().Err(err).Msg("log streamer: error listing containers from host")
		}
	}
	for _, c := range existing {
		if c.State != "running" {
			continue
		}
		ls.startReader(ctx, c)
	}

	for {
		select {
		case <-ctx.Done():
			ls.wg.Wait()
			return
		case c, ok := <-started:
			if !ok {
				ls.wg.Wait()
				return
			}
			// Whatever its state: a short job or a crash on boot is over before it is
			// first seen running. Read from its start, since lines were written before
			// this event arrived.
			key := readerKey(c.Host, c.ID)
			if _, known := ls.resume[key]; !known && !c.StartedAt.IsZero() {
				if ls.resume == nil {
					ls.resume = make(map[string]time.Time)
				}
				// A line at the resume point itself counts as already sent.
				ls.resume[key] = c.StartedAt.Add(-time.Millisecond)
			}
			ls.startReader(ctx, c)
		}
	}
}

func readerKey(hostID, containerID string) string {
	return hostID + "|" + containerID
}

func (ls *logStreamer) startReader(parent context.Context, c container.Container) {
	minRank, disabled, valid := parseMinLevel(c.Labels[cloudMinLevelLabel])
	if disabled {
		log.Debug().Str("container", c.Name).Str("host", c.Host).Msg("log streamer: container disabled via label")
		return
	}
	if !valid {
		log.Error().
			Str("container", c.Name).
			Str("host", c.Host).
			Str("label", cloudMinLevelLabel).
			Str("value", c.Labels[cloudMinLevelLabel]).
			Msg("log streamer: invalid min_level label value, ignoring (expected one of: trace, debug, info, warn, error, fatal, disabled)")
	}

	cs, err := ls.hostService.FindContainer(c.Host, c.ID, ls.labels)
	if err != nil {
		log.Debug().Err(err).Str("container", c.ID).Str("host", c.Host).Msg("log streamer: could not find container, skipping")
		return
	}

	resumeKey := readerKey(c.Host, c.ID)
	// One reader per run, not per container: a restart can be announced before the
	// old run's stream has ended, and skipping it would lose the new run.
	key := resumeKey + "|" + strconv.FormatInt(cs.Container.StartedAt.UnixNano(), 10)

	ls.mu.Lock()
	resumeAfter := ls.resume[resumeKey]
	delete(ls.resume, resumeKey)
	if _, exists := ls.readers[key]; exists {
		ls.mu.Unlock()
		return
	}
	readerCtx, cancel := context.WithCancel(parent)
	ls.readers[key] = cancel
	ls.mu.Unlock()

	ls.wg.Go(func() {
		defer func() {
			ls.mu.Lock()
			delete(ls.readers, key)
			ls.mu.Unlock()
			cancel()
		}()
		ls.runReader(readerCtx, cs, minRank, resumeAfter)
	})
}

// runReader follows logs from a single container and pushes batches directly
// to the cloud via ls.send. send() is serialised by the caller, so a slow
// cloud connection backpressures all readers — this is intentional.
//
// A zero resumeAfter starts from now. Otherwise lines after resumeAfter (and
// no older than logResumeMaxGap) are sent first, then the live stream.
func (ls *logStreamer) runReader(ctx context.Context, cs *container.ContainerService, minRank int, resumeAfter time.Time) {
	events := make(chan *container.LogEvent, logReaderChanBuffer)

	streamErr := make(chan error, 1)
	go func() {
		defer close(events)
		now := time.Now()
		if resumeAfter.IsZero() || !resumeAfter.Before(now) {
			// Start from "now" to avoid replaying historical logs on every reconnect.
			streamErr <- cs.StreamLogs(ctx, now, container.STDOUT|container.STDERR, events)
			return
		}
		if floor := now.Add(-logResumeMaxGap); resumeAfter.Before(floor) {
			resumeAfter = floor
		}
		streamErr <- ls.resumeLogs(ctx, cs, resumeAfter, now, events)
	}()

	hostID := cs.Container.Host
	containerID := cs.Container.ID
	containerName := cs.Container.Name

	log.Debug().Str("container", containerName).Str("host", hostID).Msg("log streamer: reader started")

	var batch []*pb.LogBatchEntry
	var batchBytes int
	flushTicker := time.NewTicker(logBatchFlushPeriod)
	defer flushTicker.Stop()

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := ls.send(&pb.ToolResponse{Type: &pb.ToolResponse_LogBatch{LogBatch: &pb.LogBatch{Entries: batch}}})
		batch = nil
		batchBytes = 0
		return err
	}

	defer func() {
		_ = flush()
		log.Debug().Str("container", containerName).Str("host", hostID).Msg("log streamer: reader stopped")
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-flushTicker.C:
			if err := flush(); err != nil {
				log.Debug().Err(err).Msg("log streamer: send failed")
				return
			}
		case ev, ok := <-events:
			if !ok {
				if err := <-streamErr; err != nil && ctx.Err() == nil {
					log.Debug().Err(err).Str("container", containerName).Msg("log streamer: StreamLogs ended with error")
				}
				return
			}

			if minRank > 0 {
				if r := cloudLevelRank[ev.Level]; r > 0 && r < minRank {
					continue
				}
			}

			msg := ev.RawMessage
			if msg == "" {
				msg = messageToString(ev.Message)
			}
			// Clipped here as well as at the reader: a remote agent on an older
			// version streams lines of any size, and a grouped entry grows by its
			// JSON encoding. One entry past gRPC's 4MiB frame limit makes Cloud
			// reset the whole stream, taking every other container with it.
			msg = container.TruncateLogLine(msg)

			tsNs := ev.Timestamp * int64(time.Millisecond) // LogEvent.Timestamp is UnixMilli
			if tsNs == 0 {
				tsNs = time.Now().UnixNano()
			}

			level := ev.Level
			if level == "unknown" {
				level = ""
			}

			// Flush before appending, not after, so an entry never lands in a
			// batch that is already full.
			if len(batch) >= logBatchMaxEntries || batchBytes+len(msg) > logBatchMaxBytes {
				if err := flush(); err != nil {
					log.Debug().Err(err).Msg("log streamer: send failed")
					return
				}
			}

			batch = append(batch, &pb.LogBatchEntry{
				HostId:        hostID,
				ContainerId:   containerID,
				ContainerName: containerName,
				TimestampNs:   tsNs,
				Message:       msg,
				Stream:        ev.Stream,
				Level:         level,
				LogId:         ev.Id,
			})
			batchBytes += len(msg)
		}
	}
}

// resumeLogs sends the lines in (after, now) and then follows from now. The gap
// is read as a closed range because a follow stream is capped at its last N
// lines (Docker 100, k8s 500), which would cut a long gap short. Lines are
// split at now by millisecond, LogEvent.Timestamp's unit, so the 50ms the
// Docker follow reaches back and k8s's whole-second sinceTime send nothing twice.
func (ls *logStreamer) resumeLogs(ctx context.Context, cs *container.ContainerService, after, now time.Time, events chan<- *container.LogEvent) error {
	afterMs, nowMs := after.UnixMilli(), now.UnixMilli()

	// The live stream opens before the gap is read. Opened after, it would ask
	// for "since now" only once the gap had drained, and the follow request's
	// tail (100 lines on Docker) would drop whatever a busy container wrote
	// meanwhile. Opened first, it waits on its channel until the gap is sent.
	live := make(chan *container.LogEvent, logReaderChanBuffer)
	liveErr := make(chan error, 1)
	go func() {
		defer close(live)
		liveErr <- cs.StreamLogs(ctx, now, container.STDOUT|container.STDERR, live)
	}()

	gap, err := cs.LogsBetweenDates(ctx, after, now, container.STDOUT|container.STDERR)
	if err != nil {
		log.Debug().Err(err).Str("container", cs.Container.Name).Msg("log streamer: could not read the gap, starting from now")
	} else {
		for ev := range gap {
			if ev.Timestamp != 0 && (ev.Timestamp <= afterMs || ev.Timestamp >= nowMs) {
				continue
			}
			select {
			case events <- ev:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}

	for ev := range live {
		if ev.Timestamp != 0 && ev.Timestamp < nowMs {
			continue
		}
		select {
		case events <- ev:
		case <-ctx.Done():
		}
	}
	return <-liveErr
}

// messageToString renders a LogEvent.Message of any concrete type into a
// string suitable for transport. Grouped multi-line events don't set
// RawMessage, so JSON-encode their fragment slice as a fallback.
func messageToString(m any) string {
	switch v := m.(type) {
	case nil:
		return ""
	case string:
		return v
	default:
		b, err := json.Marshal(v)
		if err != nil {
			log.Debug().Err(err).Msg("log streamer: failed to marshal message")
			return ""
		}
		return string(b)
	}
}
