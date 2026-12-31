package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type noStats struct{}

func (noStats) Start(context.Context) bool                                { return true }
func (noStats) Subscribe(context.Context, chan<- container.ContainerStat) {}
func (noStats) Stop()                                                     {}

// followClient has one container, whose follows are given by open, counted from 1.
type followClient struct {
	UpdateClient
	current atomic.Pointer[container.Container]
	opens   atomic.Int32
	open    func(ctx context.Context, n int32, since time.Time) (io.ReadCloser, error)
}

func (f *followClient) Host() container.Host { return container.Host{ID: "localhost"} }
func (f *followClient) ListContainers(context.Context, container.ContainerLabels) ([]container.Container, error) {
	return []container.Container{*f.current.Load()}, nil
}
func (f *followClient) FindContainer(context.Context, string) (container.Container, error) {
	return *f.current.Load(), nil
}
func (f *followClient) ContainerEvents(ctx context.Context, _ chan<- container.ContainerEvent) error {
	<-ctx.Done()
	return ctx.Err()
}
func (f *followClient) ContainerLogs(ctx context.Context, _ string, since time.Time, _ container.StdType) (io.ReadCloser, error) {
	return f.open(ctx, f.opens.Add(1), since)
}
func (f *followClient) FollowLogs(ctx context.Context, _ string, since time.Time, _ container.StdType) (io.ReadCloser, error) {
	return f.open(ctx, f.opens.Add(1), since)
}

func newFollowService(t *testing.T, state string, open func(ctx context.Context, n int32, since time.Time) (io.ReadCloser, error)) (*Service, *followClient, container.Container) {
	t.Helper()
	reopenWait = 10 * time.Millisecond
	t.Cleanup(func() { reopenWait = container.ReopenWait })
	client := &followClient{open: open}
	c := container.Container{ID: "123456789012", Name: "web", State: state, StartedAt: time.Unix(1_700_000_000, 0), FullyLoaded: true}
	client.current.Store(&c)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	service := &Service{client: client, store: container.NewStore(ctx, client, noStats{}, nil)}
	found, err := service.FindContainer(t.Context(), c.ID, nil)
	require.NoError(t, err)
	return service, client, found
}

func frames(lines ...string) []byte {
	var b bytes.Buffer
	for _, line := range lines {
		b.Write([]byte{1, 0, 0, 0})
		binary.Write(&b, binary.BigEndian, uint32(len(line)))
		b.WriteString(line)
	}
	return b.Bytes()
}

// ending is a follow that ends after data, staying one that goes on.
func ending(data []byte) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(data)), nil
}

func staying(ctx context.Context, data []byte) (io.ReadCloser, error) {
	r, w := io.Pipe()
	go func() {
		w.Write(data)
		<-ctx.Done()
		w.CloseWithError(ctx.Err())
	}()
	return r, nil
}

func collect(t *testing.T, events <-chan *container.LogEvent, n int) []string {
	t.Helper()
	var got []string
	for len(got) < n {
		select {
		case e := <-events:
			got = append(got, e.RawMessage)
		case <-time.After(5 * time.Second):
			t.Fatalf("only got %q", got)
		}
	}
	return got
}

// A follow that is dropped while the container runs on is opened again, from its last
// line: nothing twice, a line cut by the drop whole, and none skipped.
func TestStreamLogsReopensADroppedFollow(t *testing.T) {
	const one, two = "2026-01-01T00:00:00.1Z INFO one\n", "2026-01-01T00:00:00.2Z INFO two\n"
	const three, four = "2026-01-01T00:00:00.3Z INFO three\n", "2026-01-01T00:00:00.4Z INFO four\n"

	for name, tty := range map[string]bool{"multiplexed": false, "tty": true} {
		for _, state := range []string{"running", "paused"} {
			t.Run(name+" "+state, func(t *testing.T) {
				data := func(lines ...string) []byte {
					if !tty {
						return frames(lines...)
					}
					var b []byte
					for _, line := range lines {
						b = append(b, line...)
					}
					return b
				}
				service, _, c := newFollowService(t, state, func(ctx context.Context, n int32, since time.Time) (io.ReadCloser, error) {
					switch n {
					case 1:
						whole := data(one, two, three)
						return ending(whole[:len(whole)-4])
					case 2:
						return nil, errors.New("cannot connect to the Docker daemon")
					default:
						assert.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 200_000_000, time.UTC), since)
						return staying(ctx, data(two, three, four))
					}
				})
				c.Tty = tty

				ctx, cancel := context.WithCancel(t.Context())
				events := make(chan *container.LogEvent, 10)
				done := make(chan error, 1)
				go func() { done <- service.StreamLogs(ctx, c, time.Time{}, container.STDALL, events) }()

				assert.Equal(t, []string{"INFO one", "INFO two", "INFO three", "INFO four"}, collect(t, events, 4))
				cancel()
				<-done
				assert.Empty(t, events)
			})
		}
	}
}

// A socket proxy cuts a follow that had nothing to say. The next one starts where the
// first did, so what was written in between is not lost.
func TestStreamLogsReopensAQuietFollow(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	service, _, c := newFollowService(t, "running", func(ctx context.Context, n int32, since time.Time) (io.ReadCloser, error) {
		assert.Equal(t, from, since)
		if n == 1 {
			return ending(nil)
		}
		return staying(ctx, frames("2026-01-01T00:10:00Z ERROR late\n"))
	})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events := make(chan *container.LogEvent, 10)
	go service.StreamLogs(ctx, c, from, container.STDALL, events)
	assert.Equal(t, []string{"ERROR late"}, collect(t, events, 1))
}

// A run that is over is not followed again, whether the store knows it yet or not: the
// next run has its own start event.
func TestStreamLogsEndsWithTheRun(t *testing.T) {
	for name, change := range map[string]func(*container.Container){
		"exited":    func(c *container.Container) { c.State = "exited" },
		"restarted": func(c *container.Container) { c.StartedAt = c.StartedAt.Add(time.Minute) },
	} {
		t.Run(name, func(t *testing.T) {
			// The last line has no newline and must still come through.
			service, client, c := newFollowService(t, "running", func(context.Context, int32, time.Time) (io.ReadCloser, error) {
				return ending(frames("2026-01-01T00:00:00.1Z bye"))
			})
			now := c
			change(&now)
			client.current.Store(&now) // the store still has the old state

			events := make(chan *container.LogEvent, 10)
			assert.ErrorIs(t, service.StreamLogs(t.Context(), c, time.Time{}, container.STDALL, events), io.EOF)
			assert.Equal(t, []string{"bye"}, collect(t, events, 1))
			assert.EqualValues(t, 1, client.opens.Load())
		})
	}
}

type podmanLogClient struct{ UpdateClient }

func (podmanLogClient) Host() container.Host { return container.Host{Runtime: "podman"} }

func (podmanLogClient) ContainerLogsBetweenDates(context.Context, string, time.Time, time.Time, container.StdType) (io.ReadCloser, error) {
	return ending(frames("2026-12-25T10:00:00Z INFO reading ", "2026-12-25T10:00:00.001Z configuration\n"))
}

func TestPodmanLogFramesCanHaveDifferentTimes(t *testing.T) {
	service := &Service{client: podmanLogClient{}}
	events, err := service.LogsBetweenDates(t.Context(), container.Container{}, time.Time{}, time.Time{}, container.STDOUT)
	require.NoError(t, err)
	var messages []any
	for event := range events {
		messages = append(messages, event.Message)
	}
	assert.Equal(t, []any{"INFO reading configuration"}, messages)
}
