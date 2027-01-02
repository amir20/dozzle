package docker

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

type mockedClient struct {
	mock.Mock
	container.Client
}

func (m *mockedClient) ListContainers(ctx context.Context, filter container.ContainerLabels) ([]container.Container, error) {
	args := m.Called(ctx, filter)
	return args.Get(0).([]container.Container), args.Error(1)
}

func (m *mockedClient) FindContainer(ctx context.Context, id string) (container.Container, error) {
	args := m.Called(ctx, id)
	return args.Get(0).(container.Container), args.Error(1)
}

func (m *mockedClient) ContainerEvents(ctx context.Context, events chan<- container.ContainerEvent) error {
	args := m.Called(ctx, events)
	return args.Error(0)
}

func (m *mockedClient) ContainerStats(ctx context.Context, id string, stats chan<- container.ContainerStat) error {
	args := m.Called(ctx, id, stats)
	return args.Error(0)
}

func (m *mockedClient) Host() container.Host {
	args := m.Called()
	return args.Get(0).(container.Host)
}

func startedCollector(ctx context.Context) *StatsCollector {
	client := new(mockedClient)
	client.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{
		{
			ID:    "1234",
			Name:  "test",
			State: "running",
		},
	}, nil)
	client.On("ContainerEvents", mock.Anything, mock.AnythingOfType("chan<- container.ContainerEvent")).
		Return(nil).
		Run(func(args mock.Arguments) {
			ctx := args.Get(0).(context.Context)
			<-ctx.Done()
		})
	client.On("ContainerStats", mock.Anything, mock.Anything, mock.AnythingOfType("chan<- container.ContainerStat")).
		Return(nil).
		Run(func(args mock.Arguments) {
			stats := args.Get(2).(chan<- container.ContainerStat)
			stats <- container.ContainerStat{
				ID: "1234",
			}
		})
	client.On("Host").Return(container.Host{
		ID: "localhost",
	})

	collector := NewStatsCollector(client, container.ContainerLabels{})
	stats := make(chan container.ContainerStat)

	collector.Subscribe(ctx, stats)

	go collector.Start(ctx)

	<-stats

	return collector
}

func TestCancelers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	collector := startedCollector(ctx)

	_, ok := collector.cancelers.Load("1234")
	assert.True(t, ok, "canceler should be stored")

	assert.False(t, collector.Start(ctx), "second start should return false")
	assert.Equal(t, 2, collector.lifecycle.Holders(), "total started should be 2")

	collector.Stop()

	assert.Equal(t, 1, collector.lifecycle.Holders(), "total started should be 1")
}

func TestSecondStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	collector := startedCollector(ctx)

	assert.False(t, collector.Start(ctx), "second start should return false")
	assert.Equal(t, 2, collector.lifecycle.Holders(), "total started should be 2")

	collector.Stop()
	assert.Equal(t, 1, collector.lifecycle.Holders(), "total started should be 1")
}

func TestStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	collector := startedCollector(ctx)
	collector.Stop()
	assert.Equal(t, 0, collector.lifecycle.Holders(), "total started should be 1")
}

// fastRetries shrinks one collector's backoff so a retry test finishes in
// milliseconds. It is set on the instance before Start, so it never races with
// the goroutines of collectors other tests left running.
func fastRetries(sc *StatsCollector) *StatsCollector {
	sc.retryMin, sc.retryMax = time.Millisecond, time.Millisecond
	return sc
}

// A container's stats stream breaking is not the container going away — that
// arrives as a `die` event. This used to be one-shot, so a single transient
// error left one container permanently absent from stats while every other
// container on the host carried on: indistinguishable from an idle container,
// and unrecoverable without restarting the process.
func TestStatsStreamRetriesAfterError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	client := new(mockedClient)
	client.On("Host").Return(container.Host{ID: "localhost"})
	client.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{
		{ID: "1234", Name: "test", State: "running"},
	}, nil)
	client.On("ContainerEvents", mock.Anything, mock.Anything).
		Return(nil).
		Run(func(args mock.Arguments) { <-args.Get(0).(context.Context).Done() })

	// First attempt fails, every later attempt delivers.
	client.On("ContainerStats", mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("connection reset")).
		Once()
	client.On("ContainerStats", mock.Anything, mock.Anything, mock.Anything).
		Return(nil).
		Run(func(args mock.Arguments) {
			args.Get(2).(chan<- container.ContainerStat) <- container.ContainerStat{ID: "1234"}
		})

	collector := fastRetries(NewStatsCollector(client, container.ContainerLabels{}))
	stats := make(chan container.ContainerStat)
	collector.Subscribe(ctx, stats)
	go collector.Start(ctx)

	select {
	case s := <-stats:
		assert.Equal(t, "1234", s.ID, "stats resumed after the stream errored")
	case <-time.After(5 * time.Second):
		t.Fatal("stats never resumed after a failed stream — the retry is gone")
	}
}

// The event stream ending used to call forceStop(), which bypasses the
// reference count: every subscriber went silent at once and none was told. A
// Cloud connection holds a permanent subscription and never resubscribes, so
// that was terminal for it. It must reconnect instead.
func TestEventStreamRetriesInsteadOfStoppingTheCollector(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	reconnected := make(chan struct{}, 1)
	client := new(mockedClient)
	client.On("Host").Return(container.Host{ID: "localhost"})
	client.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{}, nil)
	client.On("ContainerStats", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()

	client.On("ContainerEvents", mock.Anything, mock.Anything).
		Return(errors.New("docker went away")).
		Once()
	client.On("ContainerEvents", mock.Anything, mock.Anything).
		Return(nil).
		Run(func(args mock.Arguments) {
			select {
			case reconnected <- struct{}{}:
			default:
			}
			<-args.Get(0).(context.Context).Done()
		})

	collector := fastRetries(NewStatsCollector(client, container.ContainerLabels{}))
	stopped := make(chan bool, 1)
	go func() { stopped <- collector.Start(ctx) }()

	select {
	case <-reconnected:
	case <-time.After(5 * time.Second):
		t.Fatal("event stream was never re-established")
	}

	// And the collector itself is still up — the old behaviour tore it down.
	select {
	case <-stopped:
		t.Fatal("collector stopped when the event stream failed")
	case <-time.After(50 * time.Millisecond):
	}
	assert.True(t, running(collector), "collector should still be running")
}

// A container started while the event stream was down sent its `start` event
// to nobody. Without a re-list on reconnect it never got a stats stream.
func TestEventStreamReconnectStreamsContainersStartedDuringGap(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	client := new(mockedClient)
	client.On("Host").Return(container.Host{ID: "localhost"})
	client.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{}, nil).Once()
	client.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{
		{ID: "5678", Name: "late", State: "running"},
	}, nil)
	client.On("ContainerEvents", mock.Anything, mock.Anything).
		Return(errors.New("docker went away")).
		Once()
	client.On("ContainerEvents", mock.Anything, mock.Anything).
		Return(nil).
		Run(func(args mock.Arguments) { <-args.Get(0).(context.Context).Done() })
	client.On("ContainerStats", mock.Anything, "5678", mock.Anything).
		Return(nil).
		Run(func(args mock.Arguments) {
			select {
			case args.Get(2).(chan<- container.ContainerStat) <- container.ContainerStat{ID: "5678"}:
			case <-args.Get(0).(context.Context).Done():
			}
		})

	collector := fastRetries(NewStatsCollector(client, container.ContainerLabels{}))
	stats := make(chan container.ContainerStat)
	collector.Subscribe(ctx, stats)
	go collector.Start(ctx)

	select {
	case s := <-stats:
		assert.Equal(t, "5678", s.ID)
	case <-time.After(5 * time.Second):
		t.Fatal("container started during the event gap never got stats")
	}
}

// A container that died while the event stream was down never sent its `die`,
// so the reconnect's re-list has to stop its stream or it retries forever.
func TestEventStreamReconnectStopsContainersGoneDuringGap(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	client := new(mockedClient)
	client.On("Host").Return(container.Host{ID: "localhost"})
	client.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{
		{ID: "gone", Name: "gone", State: "running"},
	}, nil).Once()
	client.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{}, nil)
	client.On("ContainerEvents", mock.Anything, mock.Anything).
		Return(errors.New("docker went away")).
		Once()
	client.On("ContainerEvents", mock.Anything, mock.Anything).
		Return(nil).
		Run(func(args mock.Arguments) { <-args.Get(0).(context.Context).Done() })
	stopped := make(chan struct{})
	client.On("ContainerStats", mock.Anything, "gone", mock.Anything).
		Return(nil).
		Run(func(args mock.Arguments) {
			<-args.Get(0).(context.Context).Done()
			close(stopped)
		}).
		Once()

	collector := fastRetries(NewStatsCollector(client, container.ContainerLabels{}))
	go collector.Start(ctx)

	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("stream of a container gone during the event gap was never stopped")
	}
	assert.Eventually(t, func() bool {
		_, ok := collector.cancelers.Load("gone")
		return !ok
	}, time.Second, 5*time.Millisecond)
}

// running reports whether a collector is live, read under the same lock Start
// and forceStop use.
func running(sc *StatsCollector) bool {
	return sc.lifecycle.Running()
}

func TestStopBeforeStartDoesNotLeakCollector(t *testing.T) {
	collector := NewStatsCollector(new(mockedClient), container.ContainerLabels{})
	collector.Stop()

	done := make(chan bool)
	go func() { done <- collector.Start(t.Context()) }()

	select {
	case started := <-done:
		assert.False(t, started, "start after its own stop should not run a collector")
	case <-time.After(2 * time.Second):
		t.Fatal("Start blocked, so it started a collector nobody holds")
	}
	assert.False(t, running(collector), "no collector should be running")
	assert.Equal(t, 0, collector.lifecycle.Holders())
}

func TestStopTimerEndsStartedCollector(t *testing.T) {
	old := StatsIdle
	StatsIdle = 10 * time.Millisecond
	t.Cleanup(func() { StatsIdle = old })

	client := new(mockedClient)
	client.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{}, nil)
	client.On("ContainerEvents", mock.Anything, mock.Anything).
		Return(nil).
		Run(func(args mock.Arguments) { <-args.Get(0).(context.Context).Done() })
	client.On("Host").Return(container.Host{ID: "localhost"})

	collector := NewStatsCollector(client, container.ContainerLabels{})
	done := make(chan bool)
	go func() { done <- collector.Start(t.Context()) }()

	assert.Eventually(t, func() bool { return running(collector) }, 2*time.Second, time.Millisecond)
	collector.Stop()

	select {
	case stopped := <-done:
		assert.True(t, stopped, "the stop timer should end the collector")
	case <-time.After(2 * time.Second):
		t.Fatal("stop timer never ended the collector")
	}
	assert.False(t, running(collector))
}

// After an idle stop every stream has ended but its canceler was still stored,
// so the next Start skipped every container that had been running.
func TestRestartAfterIdleStopStreamsRunningContainers(t *testing.T) {
	old := StatsIdle
	StatsIdle = 10 * time.Millisecond
	t.Cleanup(func() { StatsIdle = old })

	client := new(mockedClient)
	client.On("Host").Return(container.Host{ID: "localhost"})
	client.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{
		{ID: "1234", Name: "test", State: "running"},
	}, nil)
	client.On("ContainerEvents", mock.Anything, mock.Anything).
		Return(nil).
		Run(func(args mock.Arguments) { <-args.Get(0).(context.Context).Done() })
	client.On("ContainerStats", mock.Anything, "1234", mock.Anything).
		Return(nil).
		Run(func(args mock.Arguments) {
			select {
			case args.Get(2).(chan<- container.ContainerStat) <- container.ContainerStat{ID: "1234"}:
			case <-args.Get(0).(context.Context).Done():
			}
			<-args.Get(0).(context.Context).Done()
		})

	collector := NewStatsCollector(client, container.ContainerLabels{})
	done := make(chan bool)
	go func() { done <- collector.Start(t.Context()) }()
	assert.Eventually(t, func() bool { return running(collector) }, 2*time.Second, time.Millisecond)
	collector.Stop()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stop timer never ended the collector")
	}

	stats := make(chan container.ContainerStat)
	collector.Subscribe(t.Context(), stats)
	go collector.Start(t.Context())

	select {
	case s := <-stats:
		assert.Equal(t, "1234", s.ID)
	case <-time.After(5 * time.Second):
		t.Fatal("container running before the idle stop got no stats after restart")
	}
}

// Unpausing a container sends no start event, so one that is paused when the
// collector starts has to get its stream right away.
func TestPausedContainerGetsStats(t *testing.T) {
	client := new(mockedClient)
	client.On("Host").Return(container.Host{ID: "localhost"})
	client.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{
		{ID: "1234", Name: "test", State: "paused"},
	}, nil)
	client.On("ContainerEvents", mock.Anything, mock.Anything).
		Return(nil).
		Run(func(args mock.Arguments) { <-args.Get(0).(context.Context).Done() })
	client.On("ContainerStats", mock.Anything, "1234", mock.Anything).
		Return(nil).
		Run(func(args mock.Arguments) {
			select {
			case args.Get(2).(chan<- container.ContainerStat) <- container.ContainerStat{ID: "1234"}:
			case <-args.Get(0).(context.Context).Done():
			}
			<-args.Get(0).(context.Context).Done()
		})

	collector := NewStatsCollector(client, container.ContainerLabels{})
	stats := make(chan container.ContainerStat)
	collector.Subscribe(t.Context(), stats)
	go collector.Start(t.Context())

	select {
	case s := <-stats:
		assert.Equal(t, "1234", s.ID)
	case <-time.After(5 * time.Second):
		t.Fatal("paused container got no stats")
	}
}

// A subscriber that never reads must cost its own stats, not every other
// subscriber's: the collector fans out on one goroutine.
func TestStalledSubscriberDoesNotStarveOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		client := new(mockedClient)
		client.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{{ID: "1234", State: "running"}}, nil)
		client.On("ContainerEvents", mock.Anything, mock.Anything).Return(nil).
			Run(func(args mock.Arguments) { <-args.Get(0).(context.Context).Done() })
		client.On("ContainerStats", mock.Anything, mock.Anything, mock.Anything).Return(nil).
			Run(func(args mock.Arguments) {
				ctx := args.Get(0).(context.Context)
				stats := args.Get(2).(chan<- container.ContainerStat)
				for range 3 {
					select {
					case stats <- container.ContainerStat{ID: "1234"}:
					case <-ctx.Done():
						return
					}
				}
				<-ctx.Done()
			})
		client.On("Host").Return(container.Host{ID: "localhost"})

		collector := NewStatsCollector(client, container.ContainerLabels{})
		// Subscribers are keyed by context, so the stalled one needs its own.
		stalledCtx, stalledCancel := context.WithCancel(ctx)
		defer stalledCancel()
		collector.Subscribe(stalledCtx, make(chan container.ContainerStat)) // never read
		reader := make(chan container.ContainerStat, 64)
		collector.Subscribe(ctx, reader)
		go collector.Start(ctx)

		for i := range 3 {
			select {
			case <-reader:
			case <-time.After(2 * time.Second):
				t.Fatalf("reader got %d of 3 stats behind a stalled subscriber", i)
			}
		}
	})
}

// lateClient misses a container on its first list: the list fails, or the container
// starts right after it, before the event stream is up. No event names it either way.
type lateClient struct {
	mockedClient
	firstErr error
	lists    atomic.Int32
}

func (c *lateClient) ListContainers(context.Context, container.ContainerLabels) ([]container.Container, error) {
	if c.lists.Add(1) == 1 {
		return nil, c.firstErr
	}
	return []container.Container{{ID: "late", State: "running"}}, nil
}

func TestContainerMissedByTheFirstListGetsStats(t *testing.T) {
	for name, firstErr := range map[string]error{"list failed": errors.New("busy"), "started after the list": nil} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client := &lateClient{firstErr: firstErr}
				client.On("Host").Return(container.Host{ID: "localhost"})
				client.On("ContainerEvents", mock.Anything, mock.Anything).Return(nil).
					Run(func(args mock.Arguments) { <-args.Get(0).(context.Context).Done() })
				client.On("ContainerStats", mock.Anything, "late", mock.Anything).Return(nil).
					Run(func(args mock.Arguments) { <-args.Get(0).(context.Context).Done() })

				ctx, cancel := context.WithCancel(t.Context())
				collector := NewStatsCollector(client, container.ContainerLabels{})
				go collector.Start(ctx)
				time.Sleep(time.Minute)

				client.AssertNumberOfCalls(t, "ContainerStats", 1)
				cancel()
				synctest.Wait()
			})
		})
	}
}

// downClient is a Docker host that is away: every call fails after a moment.
type downClient struct {
	mockedClient
	lists atomic.Int32
}

func (c *downClient) ListContainers(context.Context, container.ContainerLabels) ([]container.Container, error) {
	c.lists.Add(1)
	time.Sleep(time.Duration(1+rand.IntN(5)) * time.Millisecond)
	return nil, errors.New("connection refused")
}

func (c *downClient) ContainerEvents(context.Context, chan<- container.ContainerEvent) error {
	time.Sleep(time.Duration(1+rand.IntN(5)) * time.Millisecond)
	return errors.New("connection refused")
}

// Retries must not pile up while the host is away, however long that is.
func TestListRetriesDoNotPileUpWhileTheHostIsAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := &downClient{}
		client.On("Host").Return(container.Host{ID: "localhost"})
		ctx, cancel := context.WithCancel(t.Context())
		collector := NewStatsCollector(client, container.ContainerLabels{})
		go collector.Start(ctx)

		time.Sleep(time.Hour)
		before := client.lists.Load()
		time.Sleep(10 * time.Minute)
		lists := client.lists.Load() - before
		// The event stream and the list each ask at most once per longest wait.
		assert.Positive(t, lists)
		assert.LessOrEqual(t, lists, int32(2*10*time.Minute/streamRetryMax)+2)
		cancel()
		synctest.Wait()
	})
}
