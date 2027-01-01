package logparse

import (
	"context"
	"io"
	"reflect"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amir20/dozzle/internal/container"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEventGenerator_CRLF(t *testing.T) {
	for _, tc := range []struct {
		name    string
		message string
		want    string
	}{
		{"logfmt", "msg=timeout level=error", `{"msg":"timeout","level":"error"}`},
		{"prefixed JSON", "ERROR\trequest failed\t" + `{"status":503}`, `{"level":"error","msg":"request failed","status":503}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := "2026-09-05T00:00:00Z " + tc.message + "\r\n"
			g := NewEventGenerator(t.Context(), makeFakeReader(line, container.STDOUT), container.Container{})
			event := <-g.Events
			require.NotNil(t, event)
			assert.Equal(t, "error", event.Level)
			assert.Equal(t, container.LogTypeComplex, event.Type)
			assert.JSONEq(t, tc.want, event.RawMessage)
			assert.True(t, IsErrorLine(line, container.STDOUT))
		})
	}
}

func TestCreateEvent_PreservesTrailingWhitespace(t *testing.T) {
	const message = "progress  \r"
	for _, ending := range []string{"", "\r\n"} {
		event := createEvent("2026-09-05T00:00:00Z "+message+ending, container.STDOUT)
		assert.Equal(t, message, event.Message)
	}
}

func TestEventGenerator_Pino(t *testing.T) {
	const message = `{"level":30,"time":1788571152988,"pid":1,"hostname":"example","msg":"Service started"}`
	for _, stream := range []container.StdType{container.STDOUT, container.STDERR} {
		t.Run(stream.String(), func(t *testing.T) {
			g := NewEventGenerator(context.Background(), makeFakeReader("2026-09-05T00:00:00Z "+message, stream), container.Container{})
			event := <-g.Events

			require.NotNil(t, event)
			assert.Equal(t, "info", event.Level)
			assert.Equal(t, container.LogTypeComplex, event.Type)
			assert.Equal(t, stream.String(), event.Stream)
			assert.Equal(t, message, event.RawMessage)
			data, ok := event.Message.(container.Fields[any])
			require.True(t, ok)
			level, ok := data.Get("level")
			require.True(t, ok)
			assert.Equal(t, float64(30), level)
		})
	}
}

func TestEventGenerator_Events_tty(t *testing.T) {
	input := "example input"

	g := NewEventGenerator(context.Background(), makeFakeReader(input, container.STDOUT), container.Container{Tty: true})
	event := <-g.Events

	require.NotNil(t, event, "Expected event to not be nil, but got nil")
	assert.Equal(t, input, event.Message)
	assert.Equal(t, container.LogTypeSingle, event.Type)
}

func TestEventGenerator_Events_non_tty(t *testing.T) {
	input := "example input"

	g := NewEventGenerator(context.Background(), makeFakeReader(input, container.STDOUT), container.Container{Tty: false})
	event := <-g.Events

	require.NotNil(t, event, "Expected event to not be nil, but got nil")
	assert.Equal(t, input, event.Message)
	assert.Equal(t, container.LogTypeSingle, event.Type)
}

func TestEventGenerator_Events_non_tty_close_channel(t *testing.T) {
	input := "example input"

	g := NewEventGenerator(context.Background(), makeFakeReader(input, container.STDOUT), container.Container{Tty: false})
	<-g.Events
	_, ok := <-g.Events

	assert.False(t, ok, "Expected channel to be closed")
}

func TestEventGenerator_Events_routines_done(t *testing.T) {
	input := "example input"

	g := NewEventGenerator(context.Background(), makeFakeReader(input, container.STDOUT), container.Container{Tty: false})
	<-g.Events
	assert.False(t, waitTimeout(&g.wg, 1*time.Second), "Expected routines to be done")
}

type mockLogReader struct {
	messages []string
	types    []container.StdType
	i        int
}

func (m *mockLogReader) Read() (string, container.StdType, error) {
	if m.i >= len(m.messages) {
		return "", 0, io.EOF
	}
	m.i++
	return m.messages[m.i-1], m.types[m.i-1], nil
}

func makeFakeReader(message string, stream container.StdType) LogReader {
	return &mockLogReader{
		messages: []string{message},
		types:    []container.StdType{stream},
	}
}

func waitTimeout(wg *sync.WaitGroup, timeout time.Duration) bool {
	c := make(chan struct{})
	go func() {
		defer close(c)
		wg.Wait()
	}()
	select {
	case <-c:
		return false // completed normally
	case <-time.After(timeout):
		return true // timed out
	}
}

// steadyLevellessReader emits simple, level-less, timestamped lines forever,
// spaced under both MaxGroupTimeDelta (so they look groupable) and the peek
// timeout (so peek never reports a gap). It stops when ctx is cancelled.
type steadyLevellessReader struct {
	ctx   context.Context
	base  time.Time
	step  time.Duration // timestamp spacing between consecutive lines
	delay time.Duration // wall-clock spacing between Read() calls
	i     int
}

func (r *steadyLevellessReader) Read() (string, container.StdType, error) {
	select {
	case <-r.ctx.Done():
		return "", 0, io.EOF
	case <-time.After(r.delay):
	}
	ts := r.base.Add(time.Duration(r.i) * r.step).Format(time.RFC3339Nano)
	r.i++
	return ts + " lorem ipsum dolor sit amet", container.STDOUT, nil
}

func TestEventGenerator_doesNotStallOnSustainedLevellessStream(t *testing.T) {
	// Reproduces the live-log stall: a busy container whose backlog has rotated
	// away streams from a point far past its start, so skipOrphanedLines never
	// short-circuits. With sustained level-less lines spaced under
	// MaxGroupTimeDelta, every line looks like an orphaned continuation, so the
	// skip loop buffers forever and the UI shows "no logs". The generator must
	// give up and emit instead.
	// The bubble makes the reader's per-line delay virtual, so the ~1s of
	// buffering before the generator gives up takes no wall time.
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()

		reader := &steadyLevellessReader{ctx: ctx, base: time.Now(), step: time.Millisecond, delay: time.Millisecond}
		// startedAt far in the past so the near-start short-circuit cannot fire
		g := NewEventGenerator(ctx, reader, container.Container{StartedAt: time.Now().Add(-time.Hour)})

		select {
		case event := <-g.Events:
			require.NotNil(t, event)
		case <-time.After(5 * time.Second):
			t.Fatal("no event within 5s: skipOrphanedLines stalled on a sustained level-less stream")
		}
	})
}

func Test_createEvent(t *testing.T) {
	data := container.Fields[any]{}
	data.Set("xyz", "value")
	data.Set("abc", "value2")
	type args struct {
		message string
	}
	tests := []struct {
		name string
		args args
		want *container.LogEvent
	}{
		{
			name: "empty message",
			args: args{
				message: "",
			},
			want: &container.LogEvent{
				Message: "",
			},
		}, {
			name: "simple json message",
			args: args{
				message: "2020-05-13T18:55:37.772853839Z {\"xyz\": \"value\", \"abc\": \"value2\"}",
			},
			want: &container.LogEvent{
				Message: data,
			},
		},
		{
			name: "invalid json message",
			args: args{
				message: "2020-05-13T18:55:37.772853839Z {\"key\"}",
			},
			want: &container.LogEvent{
				Message: "{\"key\"}",
			},
		},
		{
			name: "invalid json message",
			args: args{
				message: "2020-05-13T18:55:37.772853839Z 123",
			},
			want: &container.LogEvent{
				Message: "123",
			},
		},
		{
			name: "invalid logfmt message",
			args: args{
				message: "2020-05-13T18:55:37.772853839Z sample text with=equal sign",
			},
			want: &container.LogEvent{
				Message: "sample text with=equal sign",
			},
		},
		{
			name: "json array stays a string",
			args: args{
				message: "2020-05-13T18:55:37.772853839Z [1, 2]",
			},
			want: &container.LogEvent{
				Message: "[1, 2]",
			},
		},
		{
			name: "nested json keeps key order",
			args: args{
				message: "2020-05-13T18:55:37.772853839Z {\"z\": {\"b\": 1, \"a\": [{\"y\": true, \"x\": null}]}, \"m\": \"s\"}",
			},
			want: &container.LogEvent{
				Message: container.Fields[any]{
					{Key: "z", Value: container.Fields[any]{
						{Key: "b", Value: 1.0},
						{Key: "a", Value: []any{container.Fields[any]{{Key: "y", Value: true}, {Key: "x", Value: nil}}}},
					}},
					{Key: "m", Value: "s"},
				},
			},
		},
		{
			name: "empty json object",
			args: args{
				message: "2020-05-13T18:55:37.772853839Z {}",
			},
			want: &container.LogEvent{
				Message: container.Fields[any]{},
			},
		},
		{
			name: "null message",
			args: args{
				message: "2020-05-13T18:55:37.772853839Z null",
			},
			want: &container.LogEvent{
				Message: "",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := createEvent(tt.args.message, container.STDOUT); !reflect.DeepEqual(got.Message, tt.want.Message) {
				t.Errorf("createEvent() = %v, want %v", got.Message, tt.want.Message)
			}
		})
	}
}

func TestEventGenerator_ComplexLog(t *testing.T) {
	input := "2020-05-13T18:55:37.772853839Z {\"level\": \"info\", \"message\": \"test\"}"

	g := NewEventGenerator(context.Background(), makeFakeReader(input, container.STDOUT), container.Container{Tty: false})
	event := <-g.Events

	require.NotNil(t, event, "Expected event to not be nil")
	assert.Equal(t, container.LogTypeComplex, event.Type)
	_, isMap := event.Message.(container.Fields[any])
	assert.True(t, isMap, "Expected Message to be an ordered map")
}

func TestEventGenerator_GroupedSimpleLogs(t *testing.T) {
	// Create messages with same timestamp (close enough to group) where first has level
	baseTime := "2020-05-13T18:55:37.772853839Z"
	messages := []string{
		baseTime + " ERROR: Something went wrong",
		baseTime + " at line 42",
		baseTime + " in function foo",
	}

	reader := &mockLogReader{
		messages: messages,
		types:    []container.StdType{container.STDERR, container.STDERR, container.STDERR},
	}

	g := NewEventGenerator(context.Background(), reader, container.Container{Tty: false})
	event := <-g.Events

	require.NotNil(t, event, "Expected event to not be nil")
	assert.Equal(t, container.LogTypeGroup, event.Type)

	fragments, ok := event.Message.([]container.LogFragment)
	require.True(t, ok, "Expected Message to be []LogFragment")
	assert.Len(t, fragments, 3)
	assert.Equal(t, "ERROR: Something went wrong", fragments[0].Message)
	assert.Equal(t, "at line 42", fragments[1].Message)
	assert.Equal(t, "in function foo", fragments[2].Message)
}

// A Serilog trace (Cleanuparr, the *arr stack) puts the timestamp and level in
// one bracket. The header has to be read as leveled, or nothing starts a group
// and every frame ships as its own entry.
func TestEventGenerator_GroupsSerilogStackTrace(t *testing.T) {
	baseTime := "2026-09-28T09:58:00.046000000Z"
	messages := []string{
		baseTime + " [2026-09-28 09:58:00.046 ERR] [MalwareBlocker] [Radarr] Error creating download service for qBittorrent",
		baseTime + " System.Net.Http.HttpRequestException: An error occurred while sending the request.",
		baseTime + "  ---> System.IO.IOException: Unable to read data from the transport connection: Connection reset by peer.",
		baseTime + "    at System.Net.Http.HttpConnection.SendAsync(HttpRequestMessage request, Boolean async, CancellationToken cancellationToken)",
		baseTime + "    --- End of inner exception stack trace ---",
	}
	types := make([]container.StdType, len(messages))
	for i := range types {
		types[i] = container.STDOUT
	}

	g := NewEventGenerator(context.Background(), &mockLogReader{messages: messages, types: types}, container.Container{})
	event := <-g.Events

	require.NotNil(t, event)
	assert.Equal(t, container.LogTypeGroup, event.Type)
	assert.Equal(t, "error", event.Level)
	assert.Len(t, event.Message.([]container.LogFragment), len(messages))
}

// Loguru's SUCCESS has to be read as a level, or the line joins the error before it.
func TestEventGenerator_LoguruSuccessLeavesErrorGroup(t *testing.T) {
	messages := []string{
		"2026-12-30T19:54:28.959Z 2026-12-30 19:54:28.959 +00:00 | ERROR    | __main__:<module>:4 - Backup failed, retrying",
		"2026-12-30T19:54:28.960Z 2026-12-30 19:54:28.960 +00:00 | SUCCESS  | __main__:<module>:4 - Backup finished",
	}
	types := []container.StdType{container.STDERR, container.STDERR}

	g := NewEventGenerator(context.Background(), &mockLogReader{messages: messages, types: types}, container.Container{})

	var levels []string
	for event := range g.Events {
		levels = append(levels, event.Level)
	}
	assert.Equal(t, []string{"error", "info"}, levels)
}

func TestEventGenerator_GroupIsCapped(t *testing.T) {
	baseTime := "2020-05-13T18:55:37.772853839Z"
	total := maxGroupLines + 10
	messages := make([]string, 0, total)
	types := make([]container.StdType, 0, total)
	messages = append(messages, baseTime+" ERROR: dump follows")
	types = append(types, container.STDOUT)
	for i := 1; i < total; i++ {
		messages = append(messages, baseTime+" row")
		types = append(types, container.STDOUT)
	}

	g := NewEventGenerator(context.Background(), &mockLogReader{messages: messages, types: types}, container.Container{})

	first := <-g.Events
	require.NotNil(t, first)
	require.Equal(t, container.LogTypeGroup, first.Type)
	assert.Len(t, first.Message.([]container.LogFragment), maxGroupLines)

	// The rest of the run keeps the level and groups on its own.
	second := <-g.Events
	require.NotNil(t, second)
	assert.Equal(t, container.LogTypeGroup, second.Type)
	assert.Equal(t, first.Level, second.Level)
	assert.Len(t, second.Message.([]container.LogFragment), 10)
}

func TestEventGenerator_SingleSimpleLog(t *testing.T) {
	input := "2020-05-13T18:55:37.772853839Z INFO: Single log message"

	g := NewEventGenerator(context.Background(), makeFakeReader(input, container.STDOUT), container.Container{Tty: false})
	event := <-g.Events

	require.NotNil(t, event, "Expected event to not be nil")
	assert.Equal(t, container.LogTypeSingle, event.Type)
	assert.Equal(t, "INFO: Single log message", event.Message)
}

func TestEventGenerator_MixedLogs(t *testing.T) {
	// Mix of complex and simple logs
	messages := []string{
		"2020-05-13T18:55:37.772853839Z {\"level\": \"info\"}",
		"2020-05-13T18:55:38.772853839Z WARN: warning message",
	}

	reader := &mockLogReader{
		messages: messages,
		types:    []container.StdType{container.STDOUT, container.STDOUT},
	}

	g := NewEventGenerator(context.Background(), reader, container.Container{Tty: false})

	// First event should be complex
	event1 := <-g.Events
	require.NotNil(t, event1)
	assert.Equal(t, container.LogTypeComplex, event1.Type)

	// Second event should be single simple
	event2 := <-g.Events
	require.NotNil(t, event2)
	assert.Equal(t, container.LogTypeSingle, event2.Type)
}

// Tests for orphan skipping: leading levelless lines ARE skipped when container
// started well before (simulating a load-more / scroll-to-top fetch).
func TestEventGenerator_OrphanSkipped_FollowedByLeveledLog(t *testing.T) {
	baseTime := "2020-05-13T18:55:37.772853839Z"
	// Container started hours before the logs — this is a mid-stream fetch.
	containerStart := time.Date(2020, 5, 13, 10, 0, 0, 0, time.UTC)
	messages := []string{
		baseTime + " at line 42",        // orphan (no level, container started long ago)
		baseTime + " in function foo",   // orphan
		baseTime + " ERROR: Next error", // real entry with level
		baseTime + " at line 99",        // continuation of real entry
	}

	reader := &mockLogReader{
		messages: messages,
		types:    []container.StdType{container.STDERR, container.STDERR, container.STDERR, container.STDERR},
	}

	g := NewEventGenerator(context.Background(), reader, container.Container{Tty: false, StartedAt: containerStart})
	event := <-g.Events

	require.NotNil(t, event)
	assert.Equal(t, container.LogTypeGroup, event.Type)
	fragments, ok := event.Message.([]container.LogFragment)
	require.True(t, ok)
	assert.Len(t, fragments, 2)
	assert.Equal(t, "ERROR: Next error", fragments[0].Message)
	assert.Equal(t, "at line 99", fragments[1].Message)
}

func TestEventGenerator_OrphanSkipped_FollowedByComplexLog(t *testing.T) {
	baseTime := "2020-05-13T18:55:37.772853839Z"
	containerStart := time.Date(2020, 5, 13, 10, 0, 0, 0, time.UTC)
	messages := []string{
		baseTime + " at line 42",
		baseTime + " in function foo",
		baseTime + " {\"level\": \"info\", \"message\": \"test\"}",
	}

	reader := &mockLogReader{
		messages: messages,
		types:    []container.StdType{container.STDERR, container.STDERR, container.STDOUT},
	}

	g := NewEventGenerator(context.Background(), reader, container.Container{Tty: false, StartedAt: containerStart})
	event := <-g.Events

	require.NotNil(t, event)
	assert.Equal(t, container.LogTypeComplex, event.Type)
}

// When the first log is near the container start, nothing can precede it — no orphan skipping.
func TestEventGenerator_OrphanNotSkipped_NearContainerStart(t *testing.T) {
	baseTime := "2020-05-13T18:55:37.772853839Z"
	// Container started at the same time as the first log.
	containerStart := time.Date(2020, 5, 13, 18, 55, 37, 772853839, time.UTC)
	messages := []string{
		baseTime + " at line 42",
		baseTime + " in function foo",
		baseTime + " ERROR: Next error",
		baseTime + " at line 99",
	}

	reader := &mockLogReader{
		messages: messages,
		types:    []container.StdType{container.STDERR, container.STDERR, container.STDERR, container.STDERR},
	}

	g := NewEventGenerator(context.Background(), reader, container.Container{Tty: false, StartedAt: containerStart})

	// Leading lines emitted as singles since we're at the container start
	event1 := <-g.Events
	require.NotNil(t, event1)
	assert.Equal(t, container.LogTypeSingle, event1.Type)
	assert.Equal(t, "at line 42", event1.Message)

	event2 := <-g.Events
	require.NotNil(t, event2)
	assert.Equal(t, container.LogTypeSingle, event2.Type)
	assert.Equal(t, "in function foo", event2.Message)

	// Then the real grouped entry
	event3 := <-g.Events
	require.NotNil(t, event3)
	assert.Equal(t, container.LogTypeGroup, event3.Type)
	fragments, ok := event3.Message.([]container.LogFragment)
	require.True(t, ok)
	assert.Len(t, fragments, 2)
	assert.Equal(t, "ERROR: Next error", fragments[0].Message)
	assert.Equal(t, "at line 99", fragments[1].Message)
}

// A slow app prints its first lines long after the start, and a restarted
// container's log begins long before it. A read from the start keeps them both.
func TestEventGeneratorSince_KeepsTheStartOfTheLog(t *testing.T) {
	created := time.Date(2020, 5, 13, 10, 0, 0, 0, time.UTC)
	restarted := created.Add(24 * time.Hour)
	const firstLine = "Welcome to the app"

	tests := []struct {
		name string
		from time.Time
		at   time.Time // when the first line was printed
		want string
	}{
		{"whole log", time.Time{}, created.Add(8 * time.Second), firstLine},
		{"from creation", created, created.Add(8 * time.Second), firstLine},
		{"from the current run", restarted, restarted.Add(8 * time.Second), firstLine},
		{"from just before the current run", restarted.Add(-time.Millisecond), restarted.Add(8 * time.Second), firstLine},
		{"from the first run into the current one", restarted.Add(-time.Hour), restarted.Add(-time.Minute), "INFO ready"},
		{"from the middle of the first run", created.Add(time.Hour), created.Add(2 * time.Hour), "INFO ready"},
		{"from the middle of the current run", restarted.Add(time.Hour), restarted.Add(2 * time.Hour), "INFO ready"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			at := tt.at.Format(time.RFC3339Nano)
			reader := &mockLogReader{
				messages: []string{at + " " + firstLine, at + " INFO ready"},
				types:    []container.StdType{container.STDOUT, container.STDOUT},
			}
			c := container.Container{Created: created, StartedAt: restarted}

			event := <-NewEventGeneratorSince(t.Context(), reader, c, tt.from).Events
			require.NotNil(t, event)
			assert.Equal(t, tt.want, event.Message)
		})
	}
}

// Tests for orphan NOT skipped: leading levelless lines are emitted when no real logs follow.
func TestEventGenerator_OrphanNotSkipped_AllLevellessLines(t *testing.T) {
	baseTime := "2020-05-13T18:55:37.772853839Z"
	messages := []string{
		baseTime + " at line 42",
		baseTime + " in function foo",
		baseTime + " in function bar",
	}

	reader := &mockLogReader{
		messages: messages,
		types:    []container.StdType{container.STDERR, container.STDERR, container.STDERR},
	}

	g := NewEventGenerator(context.Background(), reader, container.Container{Tty: false})

	var events []*container.LogEvent
	for event := range g.Events {
		events = append(events, event)
	}

	assert.Len(t, events, 3)
	for _, event := range events {
		assert.Equal(t, container.LogTypeSingle, event.Type)
	}
}

func TestEventGenerator_OrphanNotSkipped_TimestampGapBreaksOrphanDetection(t *testing.T) {
	// Lines far apart in time — first is buffered as orphan candidate but the
	// gap breaks the chain. Both must be emitted: a single isolated levelless
	// line is not an orphan continuation, and dropping it loses real user
	// content (e.g. postgres "checkpoint starting: time" is the first event
	// of every 5-min historical window).
	containerStart := time.Date(2020, 5, 13, 10, 0, 0, 0, time.UTC)
	messages := []string{
		"2020-05-13T18:55:37.000Z some log without level",
		"2020-05-13T18:55:38.000Z another log without level",
	}

	reader := &mockLogReader{
		messages: messages,
		types:    []container.StdType{container.STDOUT, container.STDOUT},
	}

	g := NewEventGenerator(context.Background(), reader, container.Container{Tty: false, StartedAt: containerStart})

	event1 := <-g.Events
	require.NotNil(t, event1)
	assert.Equal(t, container.LogTypeSingle, event1.Type)
	assert.Equal(t, "some log without level", event1.Message)

	event2 := <-g.Events
	require.NotNil(t, event2)
	assert.Equal(t, container.LogTypeSingle, event2.Type)
	assert.Equal(t, "another log without level", event2.Message)
}

func TestEventGenerator_OrphanNotSkipped_NoTimestamp(t *testing.T) {
	// Lines without timestamps (e.g., tty/raw input) are never treated as orphans.
	input := "some raw output"

	g := NewEventGenerator(context.Background(), makeFakeReader(input, container.STDOUT), container.Container{Tty: true})
	event := <-g.Events

	require.NotNil(t, event)
	assert.Equal(t, input, event.Message)
	assert.Equal(t, container.LogTypeSingle, event.Type)
}

func TestEventGenerator_NoGroupingWhenTimestampGap(t *testing.T) {
	// Messages with different timestamps (too far apart to group)
	messages := []string{
		"2020-05-13T18:55:37.000Z ERROR: First error",
		"2020-05-13T18:55:38.000Z continuation line",
	}

	reader := &mockLogReader{
		messages: messages,
		types:    []container.StdType{container.STDERR, container.STDERR},
	}

	g := NewEventGenerator(context.Background(), reader, container.Container{Tty: false})

	// Should get two separate events (not grouped due to timestamp gap)
	event1 := <-g.Events
	require.NotNil(t, event1)
	assert.Equal(t, container.LogTypeSingle, event1.Type)

	event2 := <-g.Events
	require.NotNil(t, event2)
	assert.Equal(t, container.LogTypeSingle, event2.Type)
}

// cancelledReader returns one more line once the context is cancelled, like a
// read that was in flight, and never an error.
type cancelledReader struct{ ctx context.Context }

func (r cancelledReader) Read() (string, container.StdType, error) {
	<-r.ctx.Done()
	return "2026-12-23T07:00:00Z plain line", container.STDOUT, nil
}

func TestEventGenerator_StopsOnCancel(t *testing.T) {
	// The reader goroutine picks at random between sending the line and seeing the
	// cancelled context, so try a few times.
	for range 20 {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			g := NewEventGenerator(ctx, cancelledReader{ctx}, container.Container{})
			cancel()
			g.wg.Wait()
		})
	}
}

func TestEventGenerator_CrashHeaders(t *testing.T) {
	const at = "2026-12-25T10:00:00.000000000Z "
	python := []string{"Traceback (most recent call last):", `  File "a.py", line 4, in <module>`, `    int("x")`, "ValueError: invalid literal for int() with base 10: 'x'"}
	golang := []string{"panic: boom", "", "goroutine 1 [running]:", "main.main()", "\t/a/main.go:3 +0x4c", "exit status 2"}
	for _, test := range []struct {
		name   string
		lines  []string
		levels []string // of the entries that come out
	}{
		{"python", python, []string{"error"}},
		{"go", golang, []string{"error"}},
		{"crash right after an info line", append([]string{"INFO starting"}, golang...), []string{"info", "error"}},
		{"traceback logged with an error", append([]string{"ERROR job failed"}, python...), []string{"error"}},
		{"traceback logged with a warning", append([]string{"WARNING job failed"}, python...), []string{"warn"}},
		{"traceback logged at debug", append([]string{"DEBUG retry 1 failed"}, python...), []string{"debug"}},
		{"crash right after a warning", append([]string{"WARN disk low"}, golang...), []string{"warn", "error"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := &mockLogReader{}
			for _, line := range test.lines {
				reader.messages = append(reader.messages, at+line+"\n")
				reader.types = append(reader.types, container.STDERR)
			}
			var levels []string
			for event := range NewEventGenerator(context.Background(), reader, container.Container{}).Events {
				levels = append(levels, event.Level)
			}
			assert.Equal(t, test.levels, levels)
		})
	}
}

func TestEventGenerator_LevellessLineIsNotHeldBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Near the container start, so skipOrphanedLines does not peek either.
		start := time.Now()
		reader := &steadyLevellessReader{ctx: t.Context(), base: start, delay: time.Second}
		g := NewEventGenerator(t.Context(), reader, container.Container{StartedAt: start})
		<-g.Events
		assert.Equal(t, time.Second, time.Since(start))
	})
}

func TestEventGenerator_GroupStaysInOneStream(t *testing.T) {
	const at = "2026-12-25T10:00:00.000000000Z "
	reader := &mockLogReader{
		messages: []string{at + "ERROR db failed\n", at + "  at foo()\n", at + "GET /health 200\n"},
		types:    []container.StdType{container.STDERR, container.STDERR, container.STDOUT},
	}
	var events []*container.LogEvent
	for event := range NewEventGenerator(context.Background(), reader, container.Container{}).Events {
		events = append(events, event)
	}
	require.Len(t, events, 2)
	assert.Equal(t, container.LogTypeGroup, events[0].Type)
	assert.Equal(t, "GET /health 200", events[1].Message)
	assert.Equal(t, "unknown", events[1].Level)
	assert.Equal(t, "stdout", events[1].Stream)
}

func TestEventGenerator_OrphanStopsAtStreamChange(t *testing.T) {
	const at = "2026-12-25T10:00:00Z "
	reader := &mockLogReader{
		messages: []string{at + "  at readConfig()", at + "GET /health 200", at + "worker ready", at + "INFO listening"},
		types:    []container.StdType{container.STDERR, container.STDOUT, container.STDERR, container.STDOUT},
	}
	var messages []any
	for event := range NewEventGenerator(t.Context(), reader, container.Container{}).Events {
		messages = append(messages, event.Message)
	}
	assert.Equal(t, []any{"GET /health 200", "worker ready", "INFO listening"}, messages)
}
