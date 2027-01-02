package histogram

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeLog is a log the way `docker logs --tail N --timestamps` serves it.
type fakeLog struct {
	lines []string
	// reads records the tail size of every read, which is what a request costs.
	reads []int
}

type sliceReader struct {
	lines []string
	i     int
}

func (r *sliceReader) Read() (string, container.StdType, error) {
	if r.i >= len(r.lines) {
		return "", container.STDOUT, io.EOF
	}
	r.i++
	return r.lines[r.i-1], container.STDOUT, nil
}

func (f *fakeLog) tail(_ context.Context, n int) (LineReader, io.Closer, error) {
	f.reads = append(f.reads, n)
	start := max(0, len(f.lines)-n)
	return &sliceReader{lines: f.lines[start:]}, io.NopCloser(nil), nil
}

func (f *fakeLog) linesRead() int {
	total := 0
	for _, n := range f.reads {
		total += min(n, len(f.lines))
	}
	return total
}

// every writes one line per step from start to end, every tenth one an error.
func (f *fakeLog) every(start, end time.Time, step time.Duration) {
	i := 0
	for t := start; t.Before(end); t = t.Add(step) {
		msg := "INFO request handled"
		if i%10 == 0 {
			msg = "ERROR request failed"
		}
		f.lines = append(f.lines, fmt.Sprintf("%s %s %d", t.UTC().Format(time.RFC3339Nano), msg, i))
		i++
	}
}

// splitTail serves the log like tail, but counts a line over 16KB as the several
// records Docker stores it in, and returns the end of one the cut lands in.
func (f *fakeLog) splitTail(_ context.Context, n int) (LineReader, io.Closer, error) {
	const record = 16 * 1024
	f.reads = append(f.reads, n)
	var lines []string
	for i := len(f.lines) - 1; i >= 0 && n > 0; i-- {
		stamp, message, _ := strings.Cut(f.lines[i], " ")
		records := max(1, (len(message)+record-1)/record)
		message = message[max(0, records-n)*record:]
		n -= records
		lines = append(lines, stamp+" "+message)
	}
	slices.Reverse(lines)
	return &sliceReader{lines: lines}, io.NopCloser(nil), nil
}

var base = time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)

func newTestCounter(now time.Time) *Counter {
	c := NewCounter()
	c.now = func() time.Time { return now }
	return c
}

func TestCountMatchesBruteForce(t *testing.T) {
	log := &fakeLog{}
	log.every(base, base.Add(2*time.Hour), 700*time.Millisecond)
	c := newTestCounter(base.Add(2 * time.Hour))

	from, to, width := base.Add(30*time.Minute), base.Add(90*time.Minute), time.Minute
	h, err := c.Count(context.Background(), "a", from, to, width, log.tail)
	require.NoError(t, err)
	require.Equal(t, 60, h.Len())
	assert.True(t, h.ScannedFrom.IsZero())

	want := make([]uint32, 60)
	wantErr := make([]uint32, 60)
	for i, line := range log.lines {
		sec, ok := lineSeconds(line)
		require.True(t, ok)
		ts := time.Unix(sec, 0)
		if ts.Before(from) || !ts.Before(to) {
			continue
		}
		b := int(ts.Sub(from) / width)
		want[b]++
		if i%10 == 0 {
			wantErr[b]++
		}
	}
	assert.Equal(t, want, h.Total)
	assert.Equal(t, wantErr, h.Errors)
}

func TestCountReadsOnlyBackToTheWindow(t *testing.T) {
	log := &fakeLog{}
	// Ten hours at one line a second: 36,000 lines.
	log.every(base, base.Add(10*time.Hour), time.Second)
	now := base.Add(10 * time.Hour)
	c := newTestCounter(now)

	_, err := c.Count(context.Background(), "a", now.Add(-10*time.Minute), now, 10*time.Second, log.tail)
	require.NoError(t, err)
	// The window holds 600 lines; one small read covers it.
	assert.Equal(t, []int{initialLines}, log.reads)
	assert.Less(t, log.linesRead(), len(log.lines)/5)
}

func TestCountSizesTheNextReadFromTheRate(t *testing.T) {
	log := &fakeLog{}
	log.every(base, base.Add(10*time.Hour), 100*time.Millisecond) // 360,000 lines
	now := base.Add(10 * time.Hour)
	c := newTestCounter(now)

	h, err := c.Count(context.Background(), "a", now.Add(-2*time.Hour), now, time.Minute, log.tail)
	require.NoError(t, err)
	assert.True(t, h.ScannedFrom.IsZero())
	// 72,000 lines in the window. The first read sees the rate and the second is
	// sized to cover it, rather than doubling its way there.
	assert.Len(t, log.reads, 2)
	assert.Less(t, log.linesRead(), 72_000*2)
}

func TestCountReadsPastLinesStoredAsSeveralRecords(t *testing.T) {
	log := &fakeLog{}
	now := base.Add(time.Hour)
	log.every(base, now, time.Second)
	for i := 0; i < len(log.lines); i += 2 {
		log.lines[i] += strings.Repeat("x", 20*1024) // two records
	}

	h, err := newTestCounter(now).Count(context.Background(), "a", base, now, time.Minute, log.splitTail)
	require.NoError(t, err)
	assert.True(t, h.ScannedFrom.IsZero())
	for i, n := range h.Total {
		assert.Equal(t, uint32(60), n, "minute %d", i)
	}
}

func TestCountStopsOnceALogWithLongLinesReturnsNoMore(t *testing.T) {
	log := &fakeLog{}
	now := base.Add(time.Hour)
	log.every(base.Add(30*time.Minute), now, time.Second)
	log.lines[0] += strings.Repeat("x", 20*1024)
	// The container writes on between the reads.
	tail := func(ctx context.Context, n int) (LineReader, io.Closer, error) {
		log.every(now, now.Add(time.Second), time.Second)
		return log.splitTail(ctx, n)
	}

	h, err := newTestCounter(now).Count(context.Background(), "a", base, now, time.Minute, tail)
	require.NoError(t, err)
	assert.True(t, h.ScannedFrom.IsZero())
	assert.Equal(t, uint32(60), h.Total[30])
	assert.Len(t, log.reads, 1, "fewer records than asked for, so nothing older exists")
}

func TestCountDoesNotTakeASlightlyShortReadForTheWholeLog(t *testing.T) {
	for name, missing := range map[string]int{
		"a crash without a newline is joined to the next line": 1,
		"a 3MB line is clipped to 1MB by the reader":           191,
		"CRI-O splits short lines too":                         50,
	} {
		t.Run(name, func(t *testing.T) {
			log := &fakeLog{}
			now := base.Add(2 * time.Hour)
			log.every(base, now, time.Second)
			tail := func(ctx context.Context, n int) (LineReader, io.Closer, error) {
				return log.tail(ctx, n-missing)
			}

			h, err := newTestCounter(now).Count(context.Background(), "a", base, now, 10*time.Minute, tail)
			require.NoError(t, err)
			for i, n := range h.Total {
				assert.Equal(t, uint32(600), n, "bucket %d", i)
			}
		})
	}
}

func TestCountSaysWhereTheBudgetRanOutAfterACrashWithoutANewline(t *testing.T) {
	log := &fakeLog{}
	now := base.Add(2 * time.Hour)
	log.every(base, now, time.Second)
	c := newTestCounter(now)
	c.maxLines = 5_000

	h, err := c.Count(context.Background(), "a", base, now, 10*time.Minute, func(ctx context.Context, n int) (LineReader, io.Closer, error) {
		return log.tail(ctx, n-1)
	})
	require.NoError(t, err)
	assert.Equal(t, base.Add(40*time.Minute), h.ScannedFrom)
}

func TestCountKnowsAShortLogWithALongLineIsWholeAtTheBudget(t *testing.T) {
	log := &fakeLog{}
	now := base.Add(24 * time.Hour)
	log.every(now.Add(-20*time.Minute), now, 100*time.Millisecond)
	log.lines[len(log.lines)-100] += strings.Repeat("x", 20*1024)

	// The first read covers so little of the day that the second asks for the budget.
	c := newTestCounter(now)
	c.maxLines = 15_000
	h, err := c.Count(context.Background(), "a", base, now, time.Hour, log.splitTail)
	require.NoError(t, err)
	assert.Equal(t, []int{initialLines, 15_000}, log.reads)
	assert.True(t, h.ScannedFrom.IsZero())
	assert.Equal(t, uint32(12_000), h.Total[23])
}

func TestCountFindsTheNearestLinePastLinesStoredAsSeveralRecords(t *testing.T) {
	log := &fakeLog{}
	now := base.Add(2 * time.Hour)
	log.every(base, base.Add(time.Second), time.Second)
	log.every(base.Add(time.Hour), now, time.Second)
	for i := 1; i < len(log.lines); i++ {
		log.lines[i] += strings.Repeat("x", 20*1024)
	}

	h, err := newTestCounter(now).Count(context.Background(), "a", base.Add(10*time.Minute), base.Add(20*time.Minute), time.Minute, log.splitTail)
	require.NoError(t, err)
	assert.Equal(t, base, h.Before)
	assert.Equal(t, base.Add(time.Hour), h.After)
}

func TestCountStopsAtTheBudget(t *testing.T) {
	log := &fakeLog{}
	log.every(base, base.Add(10*time.Hour), 100*time.Millisecond)
	now := base.Add(10 * time.Hour)
	c := newTestCounter(now)
	c.maxLines = 20_000

	h, err := c.Count(context.Background(), "a", now.Add(-5*time.Hour), now, time.Minute, log.tail)
	require.NoError(t, err)
	require.False(t, h.ScannedFrom.IsZero())
	// 20,000 lines at ten a second is 2,000 seconds back from now.
	assert.Equal(t, now.Add(-2000*time.Second).Truncate(time.Minute).Add(time.Minute), h.ScannedFrom)
	for _, n := range log.reads {
		assert.LessOrEqual(t, n, 20_000)
	}
}

// A log too long to read whole is the slowest to count, so it must not be read again each time.
func TestCountKeepsWhatItReadWhenTheBudgetRanOut(t *testing.T) {
	log := &fakeLog{}
	now := base.Add(10 * time.Hour)
	log.every(base, now, 100*time.Millisecond)
	c := newTestCounter(now)
	c.maxLines = 20_000
	count := func(from, to time.Time) container.LogHistogram {
		h, err := c.Count(context.Background(), "a", from, to, time.Minute, log.tail)
		require.NoError(t, err)
		return h
	}
	first := count(now.Add(-5*time.Hour), now)

	later := now.Add(5 * time.Minute)
	log.every(now, later, 100*time.Millisecond)
	c.now = func() time.Time { return later }
	log.reads = nil

	again := count(later.Add(-5*time.Hour), later)
	assert.Equal(t, first.ScannedFrom, again.ScannedFrom)
	assert.Equal(t, []int{initialLines}, log.reads, "only the new lines are read")
	for i := range again.Total {
		want := uint32(600)
		if again.Start.Add(time.Duration(i) * time.Minute).Before(first.ScannedFrom) {
			want = 0
		}
		assert.Equal(t, want, again.Total[i], "minute %d", i)
	}
}

func TestCountServesClosedBucketsFromCache(t *testing.T) {
	log := &fakeLog{}
	log.every(base, base.Add(time.Hour), time.Second)
	now := base.Add(time.Hour)
	c := newTestCounter(now)
	from, to := now.Add(-30*time.Minute), now.Add(-10*time.Minute)

	first, err := c.Count(context.Background(), "a", from, to, time.Minute, log.tail)
	require.NoError(t, err)
	reads := len(log.reads)

	again, err := c.Count(context.Background(), "a", from, to, time.Minute, log.tail)
	require.NoError(t, err)
	assert.Equal(t, first, again)
	assert.Len(t, log.reads, reads, "a window that is entirely cached reads nothing")
}

func TestCountReadsOnlyWhatIsNewSinceTheCache(t *testing.T) {
	log := &fakeLog{}
	log.every(base, base.Add(10*time.Hour), 100*time.Millisecond)
	now := base.Add(10 * time.Hour)
	c := newTestCounter(now)

	_, err := c.Count(context.Background(), "a", now.Add(-2*time.Hour), now, time.Minute, log.tail)
	require.NoError(t, err)

	// Five minutes pass. The same "last two hours" now only needs those minutes.
	later := now.Add(5 * time.Minute)
	log.every(now, later, 100*time.Millisecond)
	c.now = func() time.Time { return later }
	log.reads = nil

	h, err := c.Count(context.Background(), "a", later.Add(-2*time.Hour), later, time.Minute, log.tail)
	require.NoError(t, err)
	assert.Equal(t, []int{initialLines}, log.reads)
	assert.EqualValues(t, 600, h.Total[len(h.Total)-2], "a full minute at ten lines a second")
	assert.EqualValues(t, 600, h.Total[0])
}

func TestCountWindowInTheFutureIsEmpty(t *testing.T) {
	log := &fakeLog{}
	log.every(base, base.Add(time.Hour), time.Second)
	now := base.Add(time.Hour)
	c := newTestCounter(now)

	h, err := c.Count(context.Background(), "a", now.Add(time.Hour), now.Add(2*time.Hour), time.Minute, log.tail)
	require.NoError(t, err)
	assert.Empty(t, log.reads)
	assert.Equal(t, make([]uint32, 60), h.Total)
}

func TestCountFindsTheNearestLinesAroundAnEmptyWindow(t *testing.T) {
	log := &fakeLog{}
	// A burst, twelve quiet hours, another burst: a container like flipt.
	log.every(base, base.Add(time.Minute), time.Second)
	log.every(base.Add(13*time.Hour), base.Add(13*time.Hour+time.Minute), time.Second)
	now := base.Add(14 * time.Hour)
	c := newTestCounter(now)

	h, err := c.Count(context.Background(), "a", base.Add(6*time.Hour), base.Add(7*time.Hour), time.Minute, log.tail)
	require.NoError(t, err)
	assert.Equal(t, make([]uint32, 60), h.Total)
	assert.Equal(t, base.Add(59*time.Second), h.Before)
	assert.Equal(t, base.Add(13*time.Hour), h.After)
}

func TestCountLeavesNearestUnsetWhenTheWindowHasLines(t *testing.T) {
	log := &fakeLog{}
	log.every(base, base.Add(time.Hour), time.Second)
	c := newTestCounter(base.Add(time.Hour))

	h, err := c.Count(context.Background(), "a", base, base.Add(time.Hour), time.Minute, log.tail)
	require.NoError(t, err)
	assert.True(t, h.Before.IsZero())
	assert.True(t, h.After.IsZero())
}

func TestCountWindowBeforeTheFirstLineHasOnlyAfter(t *testing.T) {
	log := &fakeLog{}
	log.every(base.Add(time.Hour), base.Add(2*time.Hour), time.Second)
	c := newTestCounter(base.Add(2 * time.Hour))

	h, err := c.Count(context.Background(), "a", base, base.Add(30*time.Minute), time.Minute, log.tail)
	require.NoError(t, err)
	assert.True(t, h.Before.IsZero())
	assert.Equal(t, base.Add(time.Hour), h.After)
}

func TestCountRejectsUnalignedWindows(t *testing.T) {
	c := NewCounter()
	log := &fakeLog{}
	_, err := c.Count(context.Background(), "a", base.Add(30*time.Second), base.Add(time.Hour), time.Minute, log.tail)
	assert.Error(t, err)
	_, err = c.Count(context.Background(), "a", base, base.Add(time.Hour), 1500*time.Millisecond, log.tail)
	assert.Error(t, err)
}

func TestLineSeconds(t *testing.T) {
	got, ok := lineSeconds("2026-10-02T15:04:12.502114+02:00 hello")
	assert.True(t, ok)
	assert.Equal(t, time.Date(2026, 10, 2, 13, 4, 12, 0, time.UTC).Unix(), got)
	_, ok = lineSeconds("not a timestamp")
	assert.False(t, ok)
}

// The read is shared across concurrent callers, so the first caller cancelling
// must return promptly for itself without aborting the shared scan for others.
func TestCountFirstCallerCancellingDoesNotFailSharedCaller(t *testing.T) {
	log := &fakeLog{}
	now := base.Add(time.Hour)
	log.every(base.Add(-time.Minute), now, time.Second)
	c := newTestCounter(now)

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	tail := func(ctx context.Context, n int) (LineReader, io.Closer, error) {
		if calls.Add(1) == 1 {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		start := max(0, len(log.lines)-n)
		return &sliceReader{lines: log.lines[start:]}, io.NopCloser(nil), nil
	}

	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	errA := make(chan error, 1)
	go func() {
		_, err := c.Count(ctxA, "a", base, now, time.Minute, tail)
		errA <- err
	}()
	<-started

	type result struct {
		h   container.LogHistogram
		err error
	}
	resB := make(chan result, 1)
	go func() {
		h, err := c.Count(context.Background(), "a", base, now, time.Minute, tail)
		resB <- result{h, err}
	}()
	// Let the second caller join the in-flight scan before the first leaves.
	time.Sleep(50 * time.Millisecond)

	cancelA()
	select {
	case err := <-errA:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("first caller did not return promptly after cancel")
	}

	close(release)
	gotB := <-resB
	require.NoError(t, gotB.err)
	assert.EqualValues(t, 1, calls.Load(), "concurrent callers should share one scan")
	assert.Equal(t, uint32(60), gotB.h.Total[0])
}

// A waiting caller whose own context cancels must stop waiting immediately
// while the shared scan keeps running for the other caller.
func TestCountWaitingCallerUnblocksOnCancel(t *testing.T) {
	log := &fakeLog{}
	now := base.Add(time.Hour)
	log.every(base.Add(-time.Minute), now, time.Second)
	c := newTestCounter(now)

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	tail := func(ctx context.Context, n int) (LineReader, io.Closer, error) {
		if calls.Add(1) == 1 {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
		}
		start := max(0, len(log.lines)-n)
		return &sliceReader{lines: log.lines[start:]}, io.NopCloser(nil), nil
	}

	type result struct {
		h   container.LogHistogram
		err error
	}
	resA := make(chan result, 1)
	go func() {
		h, err := c.Count(context.Background(), "a", base, now, time.Minute, tail)
		resA <- result{h, err}
	}()
	<-started

	ctxB, cancelB := context.WithCancel(context.Background())
	defer cancelB()
	errB := make(chan error, 1)
	go func() {
		_, err := c.Count(ctxB, "a", base, now, time.Minute, tail)
		errB <- err
	}()
	time.Sleep(50 * time.Millisecond)

	cancelB()
	select {
	case err := <-errB:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("waiting caller stayed blocked after its context was cancelled")
	}

	close(release)
	gotA := <-resA
	require.NoError(t, gotA.err)
	assert.EqualValues(t, 1, calls.Load())
	assert.Equal(t, uint32(60), gotA.h.Total[0])
}

// An already-cancelled caller must not start a detached scan.
func TestCountAlreadyCancelledContextSkipsScan(t *testing.T) {
	now := base.Add(time.Hour)
	c := newTestCounter(now)
	var calls atomic.Int32
	tail := func(ctx context.Context, n int) (LineReader, io.Closer, error) {
		calls.Add(1)
		return &sliceReader{}, io.NopCloser(nil), nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := c.Count(ctx, "a", base, now, time.Minute, tail)
	assert.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, calls.Load())
}

// Detached shared scans stay bounded by scanTimeout so a wedged daemon cannot
// hold a scan slot indefinitely.
func TestCountDetachedScanIsBoundedByScanTimeout(t *testing.T) {
	now := base.Add(time.Hour)
	c := newTestCounter(now)
	c.scanTimeout = 50 * time.Millisecond

	tail := func(ctx context.Context, _ int) (LineReader, io.Closer, error) {
		<-ctx.Done()
		return nil, nil, ctx.Err()
	}

	done := make(chan error, 1)
	go func() {
		_, err := c.Count(context.Background(), "a", base, now, time.Minute, tail)
		done <- err
	}()

	select {
	case err := <-done:
		assert.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(time.Second):
		t.Fatal("detached scan did not stop after scanTimeout")
	}
}
