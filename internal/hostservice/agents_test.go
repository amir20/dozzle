package hostservice

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amir20/dozzle/internal/analytics"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type closeCounter struct{ closed int }

func (c *closeCounter) Close() error {
	c.closed++
	return nil
}

// stubDialer answers each endpoint with the host or error listed for it and
// records every closer it hands out.
func stubDialer(hosts map[string]container.Host, errs map[string]error, closers map[string]*closeCounter) agentDialer {
	return func(endpoint string, _ tls.Certificate) (container.ClientService, io.Closer, error) {
		c := &closeCounter{}
		closers[endpoint] = c
		return &stubService{host: hosts[endpoint], err: errs[endpoint]}, c, nil
	}
}

func TestRetriableClientManager_AddAgentServesAndNotifies(t *testing.T) {
	closers := map[string]*closeCounter{}
	m := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{},
		stubDialer(map[string]container.Host{"nas:7007|nas": {ID: "nas-id", Name: "nas"}}, nil, closers))

	hosts := make(chan container.Host, 1)
	m.Subscribe(t.Context(), hosts)

	host, err := m.AddAgent(t.Context(), "nas:7007|nas", nil)
	require.NoError(t, err)
	assert.Equal(t, "nas-id", host.ID)

	_, ok := m.Find("nas-id")
	assert.True(t, ok)
	assert.Equal(t, "nas-id", m.AgentHostID("nas:7007|nas"))

	select {
	case published := <-hosts:
		assert.Equal(t, "nas-id", published.ID)
		assert.True(t, published.Available)
	case <-time.After(time.Second):
		t.Fatal("subscriber never heard about the new agent")
	}

	_, err = m.AddAgent(t.Context(), "nas:7007|nas", nil)
	assert.ErrorIs(t, err, ErrAgentExists)
}

// A failed add must leave nothing behind: no unavailable host, no open client.
func TestRetriableClientManager_AddAgentFailureKeepsNothing(t *testing.T) {
	closers := map[string]*closeCounter{}
	m := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{},
		stubDialer(nil, map[string]error{"down:7007": errors.New("connection refused")}, closers))

	_, err := m.AddAgent(t.Context(), "down:7007", nil)
	require.Error(t, err)

	assert.Empty(t, m.Hosts(context.Background()))
	assert.Equal(t, 1, closers["down:7007"].closed)
}

// Two addresses reaching the same agent would otherwise show one machine twice.
func TestRetriableClientManager_AddAgentRefusesDuplicateHost(t *testing.T) {
	closers := map[string]*closeCounter{}
	same := container.Host{ID: "same-id"}
	m := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{},
		stubDialer(map[string]container.Host{"a:7007": same, "b:7007": same}, nil, closers))

	_, err := m.AddAgent(t.Context(), "a:7007", nil)
	require.NoError(t, err)
	_, err = m.AddAgent(t.Context(), "b:7007", nil)
	assert.ErrorIs(t, err, ErrDuplicateHost)
	assert.Equal(t, 1, closers["b:7007"].closed)
}

func TestRetriableClientManager_RemoveAgent(t *testing.T) {
	closers := map[string]*closeCounter{}
	m := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{},
		stubDialer(map[string]container.Host{"nas:7007": {ID: "nas-id"}}, nil, closers))

	_, err := m.AddAgent(t.Context(), "nas:7007", nil)
	require.NoError(t, err)

	require.NoError(t, m.RemoveAgent("nas:7007"))
	_, ok := m.Find("nas-id")
	assert.False(t, ok)
	assert.Equal(t, 1, closers["nas:7007"].closed)
	assert.ErrorIs(t, m.RemoveAgent("nas:7007"), ErrAgentNotFound)
}

// An agent that never connected at startup is still removable.
func TestRetriableClientManager_RemoveFailedAgent(t *testing.T) {
	closers := map[string]*closeCounter{}
	m := newRetriableClientManager([]string{"down:7007"}, nil, time.Second, tls.Certificate{},
		stubDialer(nil, map[string]error{"down:7007": errors.New("refused")}, closers))
	require.Len(t, m.Hosts(context.Background()), 1)

	require.NoError(t, m.RemoveAgent("down:7007"))
	assert.Empty(t, m.Hosts(context.Background()))
}

// The endpoint keeps pointing at the host after the agent restarts under a new id.
func TestRetriableClientManager_RekeyKeepsAgentEndpoint(t *testing.T) {
	closers := map[string]*closeCounter{}
	m := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{},
		stubDialer(map[string]container.Host{"nas:7007": {ID: "old-id"}}, nil, closers))
	_, err := m.AddAgent(t.Context(), "nas:7007", nil)
	require.NoError(t, err)

	service, _ := m.Find("old-id")
	service.(*stubService).host = container.Host{ID: "new-id"}
	m.Hosts(context.Background())

	assert.Equal(t, "new-id", m.AgentHostID("nas:7007"))
	require.NoError(t, m.RemoveAgent("nas:7007"))
	_, ok := m.Find("new-id")
	assert.False(t, ok)
}

// An agent given the private pair is dialed with it, on add and on every retry.
func TestRetriableClientManager_AgentCertOverride(t *testing.T) {
	private := tls.Certificate{Certificate: [][]byte{[]byte("private")}}
	var dialed []string
	dial := func(endpoint string, certs tls.Certificate) (container.ClientService, io.Closer, error) {
		dialed = append(dialed, endpoint+"="+string(append([]byte{}, firstOr(certs)...)))
		return &stubService{host: container.Host{ID: endpoint}}, &closeCounter{}, nil
	}
	m := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{Certificate: [][]byte{[]byte("hub")}}, dial)

	_, err := m.AddAgent(t.Context(), "private:7007", &private)
	require.NoError(t, err)
	_, err = m.AddAgent(t.Context(), "shared:7007", nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"private:7007=private", "shared:7007=hub"}, dialed)
	assert.Equal(t, "private", string(m.certFor("private:7007").Certificate[0]))

	require.NoError(t, m.RemoveAgent("private:7007"))
	assert.Equal(t, "hub", string(m.certFor("private:7007").Certificate[0]))
}

func firstOr(c tls.Certificate) []byte {
	if len(c.Certificate) == 0 {
		return nil
	}
	return c.Certificate[0]
}

// A disconnect counts once when the agent stops answering, not on every look.
func TestRetriableClientManager_CountsAgentDisconnectOnce(t *testing.T) {
	analytics.Default.Take()
	closers := map[string]*closeCounter{}
	m := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{},
		stubDialer(map[string]container.Host{"nas:7007": {ID: "nas-id", Type: "agent"}}, nil, closers))
	_, err := m.AddAgent(t.Context(), "nas:7007", nil)
	require.NoError(t, err)

	m.Hosts(context.Background())
	service, _ := m.Find("nas-id")
	service.(*stubService).err = errors.New("gone")
	m.Hosts(context.Background())
	m.Hosts(context.Background())

	assert.Equal(t, 1, analytics.Default.Take().Counts["agent.disconnect"])
}

// The availability history is keyed by host id, so it has to follow a rekey and
// go away with the agent, or ids pile up and the next outage is missed.
func TestRetriableClientManager_AvailabilityFollowsRekeyAndRemoval(t *testing.T) {
	closers := map[string]*closeCounter{}
	m := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{},
		stubDialer(map[string]container.Host{"nas:7007": {ID: "old-id", Type: "agent"}}, nil, closers))
	_, err := m.AddAgent(t.Context(), "nas:7007", nil)
	require.NoError(t, err)

	m.Hosts(context.Background())
	_, ok := m.wasAvailable.Load("old-id")
	require.True(t, ok)

	service, _ := m.Find("old-id")
	service.(*stubService).host = container.Host{ID: "new-id", Type: "agent"}
	m.Hosts(context.Background())
	_, ok = m.wasAvailable.Load("old-id")
	assert.False(t, ok, "old id dropped on rekey")
	_, ok = m.wasAvailable.Load("new-id")
	assert.True(t, ok, "history moved to the new id")

	require.NoError(t, m.RemoveAgent("nas:7007"))
	assert.Equal(t, 0, m.wasAvailable.Size())
}

// An add rolled back by a remove has to reach every subscriber in that order,
// or a tab ends up listing an agent that is gone.
func TestRetriableClientManager_PublishKeepsOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		closers := map[string]*closeCounter{}
		m := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{},
			stubDialer(map[string]container.Host{"nas:7007|nas": {ID: "nas-id"}}, nil, closers))

		// Unbuffered, so every update has to wait for the reader.
		hosts := make(chan container.Host)
		m.Subscribe(t.Context(), hosts)

		for range 20 {
			_, err := m.AddAgent(t.Context(), "nas:7007|nas", nil)
			require.NoError(t, err)
			require.NoError(t, m.RemoveAgent("nas:7007|nas"))
		}

		// Updates for one host collapse to its latest state while the reader lags,
		// so what matters is that the last one it sees is the removal.
		var last container.Host
		for {
			select {
			case last = <-hosts:
				continue
			case <-time.After(200 * time.Millisecond):
			}
			break
		}
		assert.True(t, last.Removed, "the removal must not be overtaken by an earlier add")
		assert.Equal(t, "nas:7007", last.Endpoint, "removal reports the address, as Hosts does")
	})
}

// blockingService holds Host() until release is closed.
type blockingService struct {
	container.ClientService
	host    container.Host
	entered chan struct{}
	release chan struct{}
}

func (s *blockingService) Host(context.Context) (container.Host, error) {
	s.entered <- struct{}{}
	<-s.release
	return s.host, nil
}

// A Hosts call that snapshotted an agent before it was removed must not report
// it, nor leave its availability record behind.
func TestRetriableClientManager_HostsSkipsAgentRemovedMidway(t *testing.T) {
	svc := &blockingService{host: container.Host{ID: "nas-id", Type: "agent"}, entered: make(chan struct{}, 1), release: make(chan struct{})}
	m := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{}, nil)
	m.clients["nas-id"] = svc
	m.agents["nas:7007"] = connectedAgent{id: "nas-id", closer: &closeCounter{}}

	done := make(chan []container.Host)
	go func() { done <- m.Hosts(context.Background()) }()
	<-svc.entered
	require.NoError(t, m.RemoveAgent("nas:7007"))
	close(svc.release)

	assert.Empty(t, <-done)
	assert.Equal(t, 0, m.wasAvailable.Size())
}

// configService records what the hub pushed to it.
type configService struct {
	stubService
	notificationCleared bool
	cloudCleared        bool
	cloud               *types.CloudConfig
}

func (s *configService) UpdateNotificationConfig(_ context.Context, subs []types.SubscriptionConfig, dispatchers []types.DispatcherConfig, _ *int64, _ map[string]int64) error {
	s.notificationCleared = len(subs) == 0 && len(dispatchers) == 0
	return nil
}

func (s *configService) UpdateCloudConfig(_ context.Context, cc *types.CloudConfig, _ *int64) error {
	s.cloudCleared = cc == nil
	s.cloud = cc
	return nil
}

// A removed agent still runs the hub's alerts and cloud key unless the hub takes
// them back before it lets go of the connection.
func TestMultiHostService_RemoveAgentClearsPushedConfig(t *testing.T) {
	svc := &configService{host: container.Host{ID: "nas-id"}}
	dial := func(string, tls.Certificate) (container.ClientService, io.Closer, error) {
		return svc, &closeCounter{}, nil
	}
	manager := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{}, dial)
	service := NewMultiHostService(manager, time.Second)

	_, err := service.AddAgent(t.Context(), "nas:7007", nil)
	require.NoError(t, err)
	require.NoError(t, service.RemoveAgent("nas:7007"))

	assert.True(t, svc.notificationCleared)
	assert.True(t, svc.cloudCleared)
}

func TestHostSubscriber_PendingKeepsLatestPerHost(t *testing.T) {
	sub := &hostSubscriber{ctx: t.Context(), wake: make(chan struct{}, 1)}
	for range 100 {
		sub.enqueue(container.Host{ID: "a", Available: true})
		sub.enqueue(container.Host{ID: "b", Available: true})
		sub.enqueue(container.Host{ID: "a", Removed: true})
	}
	require.Len(t, sub.pending, 2)
	assert.Equal(t, "b", sub.pending[0].ID)
	assert.True(t, sub.pending[1].Removed, "a's latest state is last")
}

// switchDialer refuses every endpoint until up is flipped, and is safe to dial
// from several goroutines at once.
type switchDialer struct {
	mu sync.Mutex
	up bool
}

func (d *switchDialer) dial(endpoint string, _ tls.Certificate) (container.ClientService, io.Closer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.up {
		return nil, nil, errors.New("connection refused")
	}
	return &stubService{host: container.Host{ID: endpoint + "-id", Name: endpoint}}, &closeCounter{}, nil
}

func hostIDs(hosts []container.Host) []string {
	ids := make([]string, 0, len(hosts))
	for _, h := range hosts {
		ids = append(ids, h.ID)
	}
	return ids
}

// Agents that were down at startup and come up later are all served by the
// next retry, alongside the clients that were there all along.
func TestRetriableClientManager_RetryFailedAgentsReturnsEveryClient(t *testing.T) {
	dialer := &switchDialer{}
	m := newRetriableClientManager([]string{"a:7007", "b:7007", "c:7007"}, nil, time.Second, tls.Certificate{}, dialer.dial,
		&stubService{host: container.Host{ID: "local"}})
	require.Len(t, m.List(), 1)

	dialer.mu.Lock()
	dialer.up = true
	dialer.mu.Unlock()

	clients, errs := m.retryFailedAgents()
	require.Empty(t, errs)
	require.Len(t, clients, 4)

	assert.ElementsMatch(t, []string{"local", "a:7007-id", "b:7007-id", "c:7007-id"}, hostIDs(m.Hosts(t.Context())))
	for _, h := range m.Hosts(t.Context()) {
		assert.Truef(t, h.Available, "%s should be available", h.ID)
	}
}

// An agent that was down when the hub started is picked up by the background
// retry once it answers, and announced to subscribers, with nobody calling
// RetryAndList on its behalf.
func TestRetriableClientManager_RetryFailedHostsConnectsLateAgent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dialer := &switchDialer{}
		m := newRetriableClientManager([]string{"late:7007"}, nil, time.Second, tls.Certificate{}, dialer.dial)
		require.Empty(t, m.List())

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		updates := make(chan container.Host, 1)
		m.Subscribe(ctx, updates)
		go m.RetryFailedHosts(ctx)

		// Still down: a tick passes and it stays failed.
		time.Sleep(hostRetryInterval)
		synctest.Wait()
		require.Empty(t, m.List())

		dialer.mu.Lock()
		dialer.up = true
		dialer.mu.Unlock()

		time.Sleep(hostRetryInterval)
		synctest.Wait()
		_, ok := m.Find("late:7007-id")
		require.True(t, ok, "the late agent is served")
		host := <-updates
		assert.Equal(t, "late:7007-id", host.ID)
		assert.True(t, host.Available)
	})
}

// A remote host that was down at startup is listed as unavailable, built again
// on each retry, and once it answers it is served under the id the engine
// reports, with the placeholder it was listed under handed over as replaced.
func TestRetriableClientManager_RetryLaterConnectsPendingHost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{}, nil,
			&stubService{host: container.Host{ID: "local"}})

		var mu sync.Mutex
		up, calls := false, 0
		m.RetryLater(container.Host{ID: "tcp:nas:2375", Name: "nas", Type: "remote", Available: true},
			func(context.Context) (container.ClientService, error) {
				mu.Lock()
				defer mu.Unlock()
				calls++
				if !up {
					return nil, errors.New("connection refused")
				}
				return &stubService{host: container.Host{ID: "engine-id", Name: "nas", Type: "remote"}}, nil
			})

		listed := m.Hosts(t.Context())
		require.ElementsMatch(t, []string{"local", "tcp:nas:2375"}, hostIDs(listed))
		for _, h := range listed {
			if h.ID == "tcp:nas:2375" {
				assert.False(t, h.Available, "a pending host is listed as down")
			}
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		updates := make(chan container.Host, 1)
		m.Subscribe(ctx, updates)
		go m.RetryFailedHosts(ctx)

		time.Sleep(hostRetryInterval)
		synctest.Wait()
		_, ok := m.Find("engine-id")
		require.False(t, ok, "still down after one retry")

		mu.Lock()
		up = true
		mu.Unlock()

		time.Sleep(hostRetryInterval)
		synctest.Wait()
		_, ok = m.Find("engine-id")
		require.True(t, ok, "the late host is served")
		host := <-updates
		assert.Equal(t, "engine-id", host.ID)
		assert.Equal(t, "tcp:nas:2375", host.ReplacesID)
		assert.True(t, host.Available)
		assert.ElementsMatch(t, []string{"local", "engine-id"}, hostIDs(m.Hosts(t.Context())))

		// Connected, so it is not built again.
		mu.Lock()
		before := calls
		mu.Unlock()
		time.Sleep(hostRetryInterval)
		synctest.Wait()
		mu.Lock()
		assert.Equal(t, before, calls)
		mu.Unlock()
	})
}

// A pending host that turns out to be an engine already served is dropped
// rather than retried forever or listed twice.
func TestRetriableClientManager_RetryLaterDropsDuplicate(t *testing.T) {
	m := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{}, nil,
		&stubService{host: container.Host{ID: "engine-id"}})
	m.RetryLater(container.Host{ID: "tcp:same:2375", Name: "same", Type: "remote"},
		func(context.Context) (container.ClientService, error) {
			return &stubService{host: container.Host{ID: "engine-id"}}, nil
		})

	m.retryPending()
	require.Len(t, m.List(), 1)
	assert.Equal(t, []string{"engine-id"}, hostIDs(m.Hosts(t.Context())))
}

// A container listing never dials an agent that is down: it runs on every page
// load and event stream connect, and would wait out the timeout each time.
func TestRetriableClientManager_RetryAndListDoesNotDial(t *testing.T) {
	var dials atomic.Int32
	dial := func(string, tls.Certificate) (container.ClientService, io.Closer, error) {
		dials.Add(1)
		return nil, nil, errors.New("connection refused")
	}
	m := newRetriableClientManager([]string{"down:7007"}, nil, time.Second, tls.Certificate{}, dial,
		&stubService{host: container.Host{ID: "local"}})
	dials.Store(0)

	clients, errs := m.RetryAndList()
	assert.Empty(t, errs)
	assert.Len(t, clients, 1)
	assert.Zero(t, dials.Load())
}

// A container listing never builds a pending host: that path runs on every
// page load, and a host that swallows packets would hold it for the timeout.
func TestRetriableClientManager_RetryAndListLeavesPendingAlone(t *testing.T) {
	m := newRetriableClientManager(nil, nil, time.Second, tls.Certificate{}, nil,
		&stubService{host: container.Host{ID: "local"}})
	calls := 0
	m.RetryLater(container.Host{ID: "tcp:nas:2375", Name: "nas", Type: "remote"},
		func(context.Context) (container.ClientService, error) {
			calls++
			return nil, errors.New("connection refused")
		})

	clients, errs := m.RetryAndList()
	require.Empty(t, errs)
	require.Len(t, clients, 1)
	assert.Zero(t, calls)
}

type statsService struct {
	container.ClientService
	delay time.Duration
	stats []types.SubscriptionStats
	err   error
}

func (s *statsService) GetNotificationStats(context.Context) ([]types.SubscriptionStats, error) {
	time.Sleep(s.delay)
	return s.stats, s.err
}

// Every agent is asked, a failing one is skipped, and merged container ids
// keep the order the agents were listed in even when the first answers last.
func TestMultiHostService_FetchAgentNotificationStatsAggregatesEveryAgent(t *testing.T) {
	early := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	late := early.Add(time.Hour)
	service := NewMultiHostService(&listManager{clients: []container.ClientService{
		&statsService{delay: 50 * time.Millisecond, stats: []types.SubscriptionStats{
			{SubscriptionID: 1, TriggerCount: 2, LastTriggeredAt: &early, TriggeredContainerIDs: []string{"x", "x", "y"}},
		}},
		&statsService{err: errors.New("agent down")},
		&statsService{stats: []types.SubscriptionStats{
			{SubscriptionID: 1, TriggerCount: 3, LastTriggeredAt: &late, TriggeredContainerIDs: []string{"y", "z"}},
			{SubscriptionID: 2, TriggerCount: 1},
		}},
		&stubService{}, // not a stats provider
	}}, time.Second)

	stats := service.FetchAgentNotificationStats()

	require.Len(t, stats, 2)
	assert.Equal(t, int64(5), stats[1].TriggerCount)
	assert.Equal(t, late, *stats[1].LastTriggeredAt)
	assert.Equal(t, []string{"x", "y", "z"}, stats[1].TriggeredContainerIDs)
	assert.Equal(t, int64(1), stats[2].TriggerCount)
}
