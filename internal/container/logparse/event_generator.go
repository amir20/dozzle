package logparse

import (
	"context"
	"hash/fnv"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/amir20/dozzle/internal/container"

	"encoding/json"

	"github.com/rs/zerolog/log"
)

type EventGenerator struct {
	Events      chan *container.LogEvent
	Errors      chan error
	reader      LogReader
	next        *container.LogEvent
	buffer      chan *container.LogEvent
	wg          sync.WaitGroup
	containerID string
	createdAt   time.Time
	startedAt   time.Time
	// since is where a read that returns every line from there on begins. It is
	// nil when the reader may have left earlier lines out, as a tail does.
	since *time.Time
	ctx   context.Context
}

type LogReader interface {
	Read() (string, container.StdType, error)
}

func NewEventGenerator(ctx context.Context, reader LogReader, c container.Container) *EventGenerator {
	return newEventGenerator(ctx, reader, c, nil)
}

// NewEventGeneratorSince is NewEventGenerator for a reader that returns every
// line since from. A read that covers the start of the log, or of the current
// run, keeps its leading lines however late they were printed.
func NewEventGeneratorSince(ctx context.Context, reader LogReader, c container.Container, from time.Time) *EventGenerator {
	return newEventGenerator(ctx, reader, c, &from)
}

func newEventGenerator(ctx context.Context, reader LogReader, c container.Container, since *time.Time) *EventGenerator {
	generator := &EventGenerator{
		reader:      reader,
		buffer:      make(chan *container.LogEvent, 100),
		Errors:      make(chan error, 1),
		Events:      make(chan *container.LogEvent),
		containerID: c.ID,
		createdAt:   c.Created,
		startedAt:   c.StartedAt,
		since:       since,
		ctx:         ctx,
	}
	generator.wg.Add(2)
	go generator.consumeReader()
	go generator.processBuffer()
	return generator
}

func (g *EventGenerator) emit(event *container.LogEvent) bool {
	select {
	case g.Events <- event:
		return true
	case <-g.ctx.Done():
		return false
	}
}

func (g *EventGenerator) flushGroup(pendingGroup []*container.LogEvent) bool {
	if len(pendingGroup) == 0 {
		return true
	}

	if len(pendingGroup) == 1 {
		pendingGroup[0].Type = container.LogTypeSingle
		return g.emit(pendingGroup[0])
	}

	first := pendingGroup[0]
	fragments := make([]container.LogFragment, len(pendingGroup))
	for i, e := range pendingGroup {
		fragments[i] = container.LogFragment{Message: e.Message.(string), TimestampPrefix: e.TimestampPrefix}
	}

	return g.emit(&container.LogEvent{
		Type:        container.LogTypeGroup,
		Message:     fragments,
		Timestamp:   first.Timestamp,
		Id:          first.Id,
		Level:       first.Level,
		Stream:      first.Stream,
		ContainerID: first.ContainerID,
	})
}

// emitAsSingles emits each event individually as LogTypeSingle.
func (g *EventGenerator) emitAsSingles(events []*container.LogEvent) bool {
	for _, e := range events {
		e.Type = container.LogTypeSingle
		if !g.emit(e) {
			return false
		}
	}
	return true
}

// maxOrphanLines bounds how many leading lines skipOrphanedLines will buffer
// before giving up. A genuine orphan run is the tail of a single group split at
// a fetch boundary, which is small. A busy container streaming sustained
// level-less lines (all spaced under MaxGroupTimeDelta) would otherwise look
// like one endless orphan run and buffer forever, so the live view shows
// nothing until a timing gap appears. Past this many lines it clearly isn't a
// leftover fragment — emit what we have and resume normal processing.
const maxOrphanLines = 1000

// maxGroupLines and container.MaxLogLineBytes bound one grouped entry. Grouping
// keys only on timing and level, so a container printing a long unbroken run of
// level-less lines under MaxGroupTimeDelta apart would otherwise fold all of it
// into a single entry of unbounded size. Past either limit the group is flushed
// and the rest starts a new one.
const maxGroupLines = 1000

// isFirstLine reports whether the first event of a read is also the first line
// of the log or of the current run, because the read covers its start.
func (g *EventGenerator) isFirstLine(first *container.LogEvent) bool {
	if g.since == nil {
		return false
	}
	return !g.since.After(g.createdAt) ||
		!g.since.After(g.startedAt) && first.Timestamp >= g.startedAt.UnixMilli()
}

// skipOrphanedLines drains leading simple events without a level that look
// like orphaned continuation lines from a group already emitted in a prior
// fetch. Returns the first non-orphan event (or nil if the stream ends).
// If no non-orphan event arrives (stream ends, times out waiting, or the run
// exceeds maxOrphanLines), the buffered events are emitted as singles — they
// weren't really orphans. Lines near the container start time, or in a read
// that covers the start, are never skipped since nothing can precede them.
func (g *EventGenerator) skipOrphanedLines() *container.LogEvent {
	var orphanBuffer []*container.LogEvent
	var lastTimestamp int64

	// First event must block — we need at least one event to start.
	current := g.nextEvent()
	if current == nil {
		return nil
	}

	if g.isFirstLine(current) {
		return current
	}

	// If the first event is near the container start, there can't be prior
	// logs so nothing is orphaned — return immediately.
	if !g.startedAt.IsZero() && current.Timestamp > 0 &&
		math.Abs(float64(g.startedAt.UnixMilli()-current.Timestamp)) < 5000 {
		return current
	}

	for {
		isOrphan := current.IsSimple() && !current.HasLevel() && current.Timestamp > 0 &&
			(lastTimestamp == 0 || math.Abs(float64(lastTimestamp-current.Timestamp)) < container.MaxGroupTimeDelta)

		if !isOrphan {
			if len(orphanBuffer) > 0 {
				// If the chain broke because `current` is far in time from the
				// last buffered line, the buffered lines weren't continuations
				// of anything — they're real isolated entries. Emit them as
				// singles so first-of-window lines aren't silently dropped
				// (e.g. postgres "checkpoint starting: time" — only entry in
				// a 5-min window followed by a 0.4s-later "complete" line).
				timeGap := lastTimestamp != 0 && current.Timestamp > 0 &&
					math.Abs(float64(lastTimestamp-current.Timestamp)) >= container.MaxGroupTimeDelta
				if timeGap {
					g.emitAsSingles(orphanBuffer)
				} else {
					// A group ends at the first stream change, even if the
					// next line has no level and the streams switch back.
					skipped := 1
					for skipped < len(orphanBuffer) && orphanBuffer[skipped].Stream == orphanBuffer[0].Stream {
						skipped++
					}
					log.Debug().Int("count", skipped).Str("container", g.containerID).Msg("skipped orphaned continuation lines")
					g.emitAsSingles(orphanBuffer[skipped:])
				}
			}
			return current
		}

		lastTimestamp = current.Timestamp
		orphanBuffer = append(orphanBuffer, current)

		// A sustained run this long isn't a leftover group fragment — it's real
		// content (a busy container). Stop skipping and emit it, then resume.
		if len(orphanBuffer) >= maxOrphanLines {
			g.emitAsSingles(orphanBuffer)
			return g.nextEvent()
		}

		// Use peek (with timeout) so we don't block forever on a live stream.
		if next := g.peek(); next == nil {
			// No more events within the timeout — these aren't orphans.
			// Emit them as singles, then block for the next event so the
			// stream continues processing.
			g.emitAsSingles(orphanBuffer)
			return g.nextEvent()
		}
		if current = g.nextEvent(); current == nil {
			g.emitAsSingles(orphanBuffer)
			return nil
		}
	}
}

func (g *EventGenerator) processBuffer() {
	defer func() {
		close(g.Events)
		g.wg.Done()
	}()

	var pendingGroup []*container.LogEvent
	var groupBytes int

	// Skip leading orphaned continuation lines from a prior fetch.
	first := g.skipOrphanedLines()
	if first == nil {
		return
	}
	// Put the first real event back so the main loop picks it up.
	g.next = first

loop:
	for {
		current := g.nextEvent()
		if current == nil {
			g.flushGroup(pendingGroup)
			break loop
		}

		// Complex logs are emitted immediately
		if !current.IsSimple() {
			if !g.flushGroup(pendingGroup) {
				break loop
			}
			pendingGroup = nil
			if !g.emit(current) {
				break loop
			}
			continue
		}

		// A line without a level cannot start a group, so don't hold it for the peek timeout.
		if len(pendingGroup) == 0 && !current.HasLevel() {
			current.Type = container.LogTypeSingle
			if !g.emit(current) {
				break loop
			}
			continue
		}

		// Simple log - peek ahead to decide grouping
		next := g.peek()

		if len(pendingGroup) == 0 {
			if next != nil && next.IsSimple() && canStartGroup(current, next) {
				next.Level = current.Level
				pendingGroup = append(pendingGroup, current)
				groupBytes = len(current.Message.(string))
			} else {
				current.Type = container.LogTypeSingle
				if !g.emit(current) {
					break loop
				}
			}
			continue
		}

		pendingGroup = append(pendingGroup, current)
		groupBytes += len(current.Message.(string))

		continues := next != nil && next.IsSimple() && canContinueGroup(pendingGroup[len(pendingGroup)-1], next, pendingGroup[0].Level)
		if continues {
			// Carried even when the group is full, so the rest of the run
			// starts a new group at the same level instead of trickling out
			// as level-less singles.
			next.Level = pendingGroup[0].Level
		}
		if !continues || len(pendingGroup) >= maxGroupLines || groupBytes >= container.MaxLogLineBytes {
			if !g.flushGroup(pendingGroup) {
				break loop
			}
			pendingGroup = nil
		}
	}
}

func (g *EventGenerator) nextEvent() *container.LogEvent {
	if g.next != nil {
		event := g.next
		g.next = nil
		return event
	}
	event, ok := <-g.buffer
	if !ok {
		return nil
	}
	return event
}

// canStartGroup checks if current can start a group with next
func canStartGroup(current, next *container.LogEvent) bool {
	return current.HasLevel() && canContinueGroup(current, next, current.Level)
}

// canContinueGroup checks if next can be appended after prev in a group.
// Lines without a level always continue the group. Lines with the same level
// as the group also continue it (e.g. repeated error lines in a stack trace), and
// so does a Python traceback, which loggers print after a message of any level.
// The other crash headers are only printed when the program dies.
// A line of the other stream is a different message, however close in time.
func canContinueGroup(prev, next *container.LogEvent, groupLevel string) bool {
	if prev.Stream != next.Stream {
		return false
	}
	message, _ := next.Message.(string)
	return (!next.HasLevel() || next.Level == groupLevel || strings.HasPrefix(message, traceback)) && prev.IsCloseToTime(next)
}

func (g *EventGenerator) consumeReader() {
	defer g.wg.Done()
	// On every return, a cancelled context included: processBuffer waits on it.
	defer close(g.buffer)

	for {
		message, streamType, readerError := g.reader.Read()
		if message != "" {
			logEvent := createEvent(message, streamType)
			logEvent.ContainerID = g.containerID
			logEvent.Level = guessLogLevel(logEvent)
			// processBuffer stops draining as soon as emit sees the context end,
			// so an unguarded send here parks this goroutine, and the reader it
			// holds, for the life of the process once the buffer fills.
			select {
			case g.buffer <- logEvent:
			case <-g.ctx.Done():
				return
			}
		}

		if readerError != nil {
			g.Errors <- readerError
			return
		}
	}
}

func (g *EventGenerator) peek() *container.LogEvent {
	if g.next != nil {
		return g.next
	}
	select {
	case event := <-g.buffer:
		g.next = event
		return g.next
	case <-time.After(50 * time.Millisecond):
		return nil
	}
}

func createEvent(message string, streamType container.StdType) *container.LogEvent {
	h := fnv.New32a()
	h.Write([]byte(message))
	// The agent and Cloud streams are protobuf, which refuses invalid UTF-8 and ends
	// the whole stream over it. After the hash, so ids stay what they were.
	message = strings.ToValidUTF8(message, "\uFFFD")
	logEvent := &container.LogEvent{Id: h.Sum32(), Message: message, Stream: streamType.String(), Type: container.LogTypeSingle}
	if index := strings.IndexByte(message, ' '); index != -1 {
		if timestamp, err := time.Parse(time.RFC3339Nano, message[:index]); err == nil {
			logEvent.Timestamp = timestamp.UnixMilli()
			message = message[index+1:]
			// A TTY can turn LF into CRLF. Keep a lone CR in the message.
			if line, ok := strings.CutSuffix(message, "\n"); ok {
				message = strings.TrimSuffix(line, "\r")
			}
			logEvent.Message = message
			logEvent.RawMessage = message
			if message == "" {
				logEvent.Message = "" // empty message so do nothing
			} else if json.Valid([]byte(message)) {
				if data, err := container.ParseFields([]byte(message)); err == nil {
					if data == nil {
						logEvent.Message = ""
					} else {
						logEvent.Message = data
						logEvent.Type = container.LogTypeComplex
					}
				}
			} else if data, ok := parsePrefixedJSON(message, logEvent.Timestamp); ok {
				logEvent.Message = data
				logEvent.Type = container.LogTypeComplex
				// Complex entries carry JSON in RawMessage; LogDetails parses it.
				if raw, err := json.Marshal(data); err == nil {
					logEvent.RawMessage = string(raw)
				}
			} else if data, err := ParseLogFmt(message); err == nil {
				logEvent.Message = data
				logEvent.Type = container.LogTypeComplex
				data, err := json.Marshal(data)
				if err != nil {
					log.Error().Err(err).Msg("failed to marshal json")
				}
				logEvent.RawMessage = string(data)
			} else {
				logEvent.TimestampPrefix = timestampPrefixLen(message, logEvent.Timestamp)
			}
		}
	}
	return logEvent
}
