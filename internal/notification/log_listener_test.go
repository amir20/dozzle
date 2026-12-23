package notification

import (
	"context"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/puzpuzpuz/xsync/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// shortLivedClient emulates a k8s CronJob pod: StreamLogs emits its output and
// returns immediately because the container has already exited.
type shortLivedClient struct {
	container.ClientService
	c container.Container
}

func (s *shortLivedClient) ListContainers(context.Context, container.ContainerLabels) ([]container.Container, error) {
	return nil, nil
}

func (s *shortLivedClient) SubscribeContainersStarted(context.Context, chan<- container.Container) {}

func (s *shortLivedClient) FindContainer(context.Context, string, container.ContainerLabels) (container.Container, error) {
	return s.c, nil
}

func (s *shortLivedClient) Host(context.Context) (container.Host, error) {
	return container.Host{ID: "host"}, nil
}

func (s *shortLivedClient) StreamLogs(_ context.Context, c container.Container, _ time.Time, _ container.StdType, ch chan<- *container.LogEvent) error {
	ch <- &container.LogEvent{ContainerID: c.ID, Message: "hello"}
	return nil
}

type matchAll struct{}

func (matchAll) ShouldListenToContainer(container.Container, container.Host) bool { return true }

func TestFindContainerAfterShortLivedStreamEnds(t *testing.T) {
	ctx := t.Context()

	c := container.Container{ID: "default:hello-29824580-tznrr:hello", Name: "hello"}
	client := &shortLivedClient{c: c}
	l := NewContainerLogListener(ctx, []container.ClientService{client})
	require.NoError(t, l.Start(matchAll{}))

	l.startListening(c, client, time.Now())

	event := <-l.LogChannel()
	// Give the stream goroutine time to return and clean up, as it does in
	// production before the processor gets to the buffered event.
	require.Eventually(t, func() bool { return !l.isListening(c.ID) }, time.Second, time.Millisecond)

	_, _, err := l.FindContainerWithHost(ctx, event.ContainerID, nil)
	require.NoError(t, err)
}

// A log alert scoped by hostName must actually start streaming. See #5556.
func TestManager_ShouldListenToContainer_hostName(t *testing.T) {
	m := &Manager{subscriptions: xsync.NewMap[int, *Subscription]()}
	sub := &Subscription{Enabled: true, LogExpression: "true", ContainerExpression: `hostName == "cloudy"`}
	require.NoError(t, sub.CompileExpressions())
	m.subscriptions.Store(1, sub)

	c := container.Container{ID: "abc", Host: "h1"}
	assert.True(t, m.ShouldListenToContainer(c, container.Host{ID: "h1", Name: "cloudy"}))
	assert.False(t, m.ShouldListenToContainer(c, container.Host{ID: "h2", Name: "other"}))
}

// clusterClient is one client for a whole cluster, as on k8s: Host is only the first
// node, and has no core count.
type clusterClient struct {
	shortLivedClient
}

func (c *clusterClient) Host(context.Context) (container.Host, error) {
	return container.Host{ID: "machine-id", Name: "node-a"}, nil
}

func (c *clusterClient) FindContainer(_ context.Context, id string, _ container.ContainerLabels) (container.Container, error) {
	return container.Container{ID: id, Host: "node-b"}, nil
}

func (c *clusterClient) HostOf(k container.Container) container.Host {
	return container.Host{ID: k.Host, Name: k.Host, NCPU: 16}
}

// Every alert named the first node, and CPU load was divided by one core.
func TestListenersUseTheNodeAContainerRunsOn(t *testing.T) {
	clients := []container.ClientService{&clusterClient{}}
	want := container.Host{ID: "node-b", Name: "node-b", NCPU: 16}

	logs := NewContainerLogListener(t.Context(), clients)
	assert.Equal(t, want, logs.hostOf(container.Container{Host: "node-b"}))
	_, host, err := logs.FindContainerWithHost(t.Context(), "ns:pod:app", nil)
	assert.NoError(t, err)
	assert.Equal(t, want, host)

	_, host, err = NewContainerStatsListener(t.Context(), clients).findContainerWithHost(t.Context(), "ns:pod:app")
	assert.NoError(t, err)
	assert.Equal(t, want, host)

	_, host, err = NewContainerEventListener(t.Context(), clients).findContainerWithHost(t.Context(), "ns:pod:app")
	assert.NoError(t, err)
	assert.Equal(t, want, host)
}
