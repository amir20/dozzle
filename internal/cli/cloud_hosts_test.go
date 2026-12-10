package cli

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/cloud"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/hostservice"
	"github.com/stretchr/testify/assert"
)

// fakeClientService is a ClientService that only knows its own host. Every
// other method is left nil on the embedded interface — the cloud host service
// selection logic under test never calls them.
type fakeClientService struct {
	container.ClientService
	host container.Host

	subscribed atomic.Bool // set when SubscribeContainersStarted is called
}

func (f *fakeClientService) Host(context.Context) (container.Host, error) {
	return f.host, nil
}

func (f *fakeClientService) SubscribeContainersStarted(context.Context, chan<- container.Container) {
	f.subscribed.Store(true)
}

// fakeClientManager mimics a hub: one local docker daemon plus one
// --remote-agent endpoint. LocalClientServices filters agents out, exactly as
// the real managers do by concrete type.
type fakeClientManager struct {
	mu    sync.Mutex
	local container.ClientService
	agent container.ClientService
}

// addAgent makes an agent reachable, standing in for one that was down at boot
// and joined later.
func (m *fakeClientManager) addAgent(s container.ClientService) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agent = s
}

func (m *fakeClientManager) Find(id string) (container.ClientService, bool) {
	for _, s := range m.all() {
		if h, _ := s.Host(context.Background()); h.ID == id {
			return s, true
		}
	}
	return nil, false
}

// all skips a nil agent so a hub can be built with its agent still unreachable.
func (m *fakeClientManager) all() []container.ClientService {
	m.mu.Lock()
	defer m.mu.Unlock()

	var services []container.ClientService
	if m.local != nil {
		services = append(services, m.local)
	}
	if m.agent != nil {
		services = append(services, m.agent)
	}
	return services
}

func (m *fakeClientManager) List() []container.ClientService { return m.all() }

func (m *fakeClientManager) RetryAndList() ([]container.ClientService, []error) {
	return m.all(), nil
}

func (m *fakeClientManager) Subscribe(ctx context.Context, channel chan<- container.Host) {}

func (m *fakeClientManager) Hosts(ctx context.Context) []container.Host {
	hosts := make([]container.Host, 0, 2)
	for _, s := range m.all() {
		h, _ := s.Host(ctx)
		hosts = append(hosts, h)
	}
	return hosts
}

func (m *fakeClientManager) LocalClients() []container.Client { return nil }

func (m *fakeClientManager) LocalClientServices() []container.ClientService {
	if m.local == nil {
		return nil
	}
	return []container.ClientService{m.local}
}

func newFakeHub() *hostservice.MultiHostService {
	return hostservice.NewMultiHostService(&fakeClientManager{
		local: &fakeClientService{host: container.Host{ID: "local-id", Name: "hub", Type: "local"}},
		agent: &fakeClientService{host: container.Host{ID: "agent-id", Name: "home-assistant", Type: "agent"}},
	}, time.Second)
}

func hostIDs(hosts []container.Host) []string {
	ids := make([]string, 0, len(hosts))
	for _, h := range hosts {
		ids = append(ids, h.ID)
	}
	return ids
}

// A hub with a --remote-agent is the only process that knows about that agent,
// so the cloud must see it. Scoping the cloud view to local docker hid every
// agent from Dozzle Cloud entirely — no host, no containers, no logs, no metrics.
func TestNewCloudHostService_ServerModeIncludesAgents(t *testing.T) {
	svc := newCloudHostService("server", newFakeHub())

	assert.ElementsMatch(t, []string{"local-id", "agent-id"}, hostIDs(svc.Hosts()))
}

// Swarm is the exception: every replica discovers every peer, so a replica
// reporting the whole fleet would multiply hosts — and duplicate log and stat
// ingestion — by replica count on the cloud side.
func TestNewCloudHostService_SwarmModeStaysLocal(t *testing.T) {
	svc := newCloudHostService("swarm", newFakeHub())

	assert.Equal(t, []string{"local-id"}, hostIDs(svc.Hosts()))
}

// Container configs are the exception the other way: each agent sends its
// own, hashed with its own key, so the hub sends only its docker hosts. Two
// senders would make every start read as a label change.
func TestNewConfigHostService_LeavesAgentsToThemselves(t *testing.T) {
	svc := newConfigHostService("server", newFakeHub())

	assert.Equal(t, []string{"local-id"}, hostIDs(svc.Hosts()))
	assert.Nil(t, newConfigHostService("k8s", newFakeHub()), "k8s sends no configs yet")
}

// Logs and stats are the same: each agent streams its own host over its own
// cloud connection, so a hub that streamed them too sent every agent's logs and
// stats to the cloud twice. Tools still see the whole fleet.
func TestNewStreamHostService_LeavesAgentsToThemselves(t *testing.T) {
	local := &fakeClientService{host: container.Host{ID: "local-id", Name: "hub", Type: "local"}}
	agent := &fakeClientService{host: container.Host{ID: "agent-id", Name: "home-assistant", Type: "agent"}}
	hub := hostservice.NewMultiHostService(&fakeClientManager{local: local, agent: agent}, time.Second)

	svc := newStreamHostService("server", hub)
	assert.Equal(t, []string{"local-id"}, hostIDs(svc.Hosts()))

	lshs, ok := svc.(interface {
		SubscribeContainersStarted(context.Context, chan<- container.Container, container.ContainerFilter)
	})
	if !ok {
		t.Fatal("stream host service must support log streaming")
	}
	lshs.SubscribeContainersStarted(t.Context(), make(chan container.Container, 1), func(*container.Container) bool { return true })
	assert.True(t, local.subscribed.Load(), "the hub's own docker host is streamed")
	assert.False(t, agent.subscribed.Load(), "an agent streams itself; the hub must not stream it again")

	assert.ElementsMatch(t, []string{"local-id", "agent-id"}, hostIDs(newCloudHostService("server", hub).Hosts()), "tools still see every host")
}

// A hub with no docker daemon of its own (only --remote-agent) streams nothing:
// every host it knows streams itself.
func TestNewStreamHostService_HubWithoutLocalDockerStreamsNothing(t *testing.T) {
	agent := &fakeClientService{host: container.Host{ID: "agent-id", Name: "home-assistant", Type: "agent"}}
	hub := hostservice.NewMultiHostService(&fakeClientManager{agent: agent}, time.Second)

	svc := newStreamHostService("server", hub)
	assert.Empty(t, svc.Hosts())
	list, errs := svc.ListAllContainers(container.ContainerLabels{})
	assert.Empty(t, list)
	assert.Empty(t, errs)
}

// k8s streams the same view its tools use. That view is a *cloudHostService,
// the only type that stamps each stat sample with its host: the cluster service
// itself has no SubscribeStats for cloud samples, and handing it over directly
// silently stopped k8s stats.
func TestNewStreamHostService_K8sStreamsLikeTools(t *testing.T) {
	hub := newFakeHub()
	svc := newStreamHostService("k8s", hub)
	_, ok := svc.(cloud.StatsStreamHostService)
	assert.True(t, ok, "k8s must still stream stats")
	_, ok = svc.(cloud.LogStreamHostService)
	assert.True(t, ok, "k8s must still stream logs")
}

// An agent that is unreachable at boot joins later through RetryAndList. The
// cloud view reads the fleet per call rather than snapshotting it at startup,
// so such an agent appears without a restart.
func TestCloudHostService_PicksUpLateJoiningAgents(t *testing.T) {
	mgr := &fakeClientManager{
		local: &fakeClientService{host: container.Host{ID: "local-id", Name: "hub", Type: "local"}},
	}
	svc := newCloudHostService("server", hostservice.NewMultiHostService(mgr, time.Second))
	assert.Equal(t, []string{"local-id"}, hostIDs(svc.Hosts()))

	mgr.addAgent(&fakeClientService{host: container.Host{ID: "agent-id", Name: "home-assistant", Type: "agent"}})

	assert.ElementsMatch(t, []string{"local-id", "agent-id"}, hostIDs(svc.Hosts()))
}

// Appearing in Hosts() is not enough — a late agent has to be picked up by the
// log and stat subscriptions too, or the cloud sees the host and never a line
// from it. SubscribeAvailableHosts only fires on the unreachable-to-reachable
// edge, so the re-attach timer is what has to carry this.
func TestCloudHostService_SubscribesLateJoiningAgents(t *testing.T) {
	reattachInterval = 10 * time.Millisecond
	t.Cleanup(func() { reattachInterval = time.Minute })

	local := &fakeClientService{host: container.Host{ID: "local-id", Name: "hub", Type: "local"}}
	mgr := &fakeClientManager{local: local}
	svc := newCloudHostService("server", hostservice.NewMultiHostService(mgr, time.Second))

	ctx := t.Context()
	svc.SubscribeContainersStarted(ctx, make(chan container.Container, 1), func(*container.Container) bool { return true })
	assert.True(t, local.subscribed.Load())

	agent := &fakeClientService{host: container.Host{ID: "agent-id", Name: "home-assistant", Type: "agent"}}
	mgr.addAgent(agent)

	assert.Eventually(t, agent.subscribed.Load, time.Second, 5*time.Millisecond)
}

// A service that drops out of the list (an agent removed from the UI) has its
// subscription ended, rather than keeping a forwarder alive until the cloud
// connection closes. One still listed is never subscribed twice.
func TestServiceSubscriptionsEndsRemovedServices(t *testing.T) {
	a := &fakeClientService{host: container.Host{ID: "a"}}
	b := &fakeClientService{host: container.Host{ID: "b"}}
	subs := serviceSubscriptions{}
	started := map[container.ClientService]context.Context{}
	start := func(ctx context.Context, s container.ClientService) bool {
		started[s] = ctx
		return true
	}

	subs.sync(t.Context(), []container.ClientService{a, b}, start)
	subs.sync(t.Context(), []container.ClientService{a}, start)

	assert.Len(t, started, 2)
	assert.NoError(t, started[a].Err())
	assert.ErrorIs(t, started[b].Err(), context.Canceled)
	assert.Len(t, subs, 1)
}
