package hostservice

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/notification"
	"github.com/amir20/dozzle/types"
	"github.com/puzpuzpuz/xsync/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// keyService records the last cloud key another node pushed to it.
type keyService struct {
	stubService
	mu     sync.Mutex
	key    string
	pushes int
}

func (s *keyService) UpdateNotificationConfig(context.Context, []types.SubscriptionConfig, []types.DispatcherConfig, *int64, map[string]int64) error {
	return nil
}

func (s *keyService) UpdateCloudConfig(_ context.Context, cc *types.CloudConfig, _ *int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pushes++
	s.key = ""
	if cc != nil {
		s.key = cc.APIKey
	}
	return nil
}

func (s *keyService) got() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.key
}

func (s *keyService) pushed() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pushes
}

type localEngine struct{ container.Client }

func (localEngine) Host() container.Host { return container.Host{ID: "self"} }

// swarmOf is a node whose tasks.<service> lookup returns what up does.
func swarmOf(peers map[string]*keyService, agents map[string]container.ClientService, up func() []net.IP) *MultiHostService {
	return NewMultiHostService(&SwarmClientManager{
		clients:      map[string]container.ClientService{},
		peers:        map[string]swarmPeer{},
		localClient:  localEngine{},
		subscribers:  xsync.NewMap[*hostSubscriber, struct{}](),
		agentManager: managerWith(agents),
		timeout:      time.Second,
		lookup:       func(string) ([]net.IP, error) { return up(), nil },
		dial: func(endpoint string, _ tls.Certificate) (container.ClientService, io.Closer, error) {
			return peers[endpoint], &closeCounter{}, nil
		},
	}, time.Second)
}

// The page came from a node that knows this one.
func TestSwarm_FindsANodeItHasNotMetYet(t *testing.T) {
	peer := &keyService{host: container.Host{ID: "two"}}
	m := swarmOf(map[string]*keyService{"10.0.0.2:7007": peer}, nil, func() []net.IP { return []net.IP{net.IPv4(10, 0, 0, 2)} })

	found, ok := m.manager.Find("two")
	assert.True(t, ok)
	assert.Same(t, peer, found)
	_, ok = m.manager.Find("gone")
	assert.False(t, ok)
}

// Nothing lists containers here, as when nobody opens the UI on this node.
func TestSwarm_ChangesReachNodesWithoutAVisit(t *testing.T) {
	t.Chdir(t.TempDir())
	old := findNodesInterval
	findNodesInterval = 200 * time.Millisecond
	t.Cleanup(func() { findNodesInterval = old })
	peers := map[string]*keyService{
		"10.0.0.2:7007": {stubService: stubService{host: container.Host{ID: "two"}}},
		"10.0.0.3:7007": {stubService: stubService{host: container.Host{ID: "three"}}},
	}
	var mu sync.Mutex
	var up []net.IP
	join := func(ip string) {
		mu.Lock()
		defer mu.Unlock()
		up = append(up, net.ParseIP(ip))
	}
	m := swarmOf(peers, nil, func() []net.IP {
		mu.Lock()
		defer mu.Unlock()
		return append([]net.IP(nil), up...)
	})
	require.NoError(t, m.StartNotificationManager(t.Context(), false, 0, nil))
	m.SetCloudConfig(&notification.CloudConfig{APIKey: "key"})

	for _, ip := range []string{"10.0.0.2", "10.0.0.3"} {
		join(ip)
		assert.Eventually(t, func() bool { return peers[ip+":7007"].got() == "key" }, 5*time.Second, 5*time.Millisecond, ip)
	}
}

// Nodes not updated yet take an empty config as a removal, so a node that never
// had one must not send it to them. Updated ones answer it with theirs.
func TestSwarm_NodeWithoutConfigAsksOnlyUpdatedNodes(t *testing.T) {
	t.Chdir(t.TempDir())
	older := &keyService{host: container.Host{ID: "older"}}
	updated := &keyService{host: container.Host{ID: "updated", ConfigVersions: true}}
	agent := &keyService{host: container.Host{ID: "agent"}}
	m := swarmOf(map[string]*keyService{"10.0.0.2:7007": older, "10.0.0.3:7007": updated},
		map[string]container.ClientService{"agent": agent},
		func() []net.IP { return []net.IP{net.ParseIP("10.0.0.2"), net.ParseIP("10.0.0.3")} })
	require.NoError(t, m.StartNotificationManager(t.Context(), false, 0, nil))

	// The agent gets one at startup and one after the nodes are found.
	assert.Eventually(t, func() bool { return updated.pushed() >= 1 && agent.pushed() >= 2 }, 5*time.Second, 5*time.Millisecond)
	assert.Zero(t, older.pushed())
}

// The others may not be able to answer yet, see askInterval.
func TestSwarm_NodeWithoutConfigKeepsAsking(t *testing.T) {
	t.Chdir(t.TempDir())
	old := askInterval
	askInterval = 20 * time.Millisecond
	t.Cleanup(func() { askInterval = old })
	peer := &keyService{host: container.Host{ID: "two", ConfigVersions: true}}
	m := swarmOf(map[string]*keyService{"10.0.0.2:7007": peer}, nil, func() []net.IP { return []net.IP{net.ParseIP("10.0.0.2")} })
	require.NoError(t, m.StartNotificationManager(t.Context(), false, 0, nil))
	assert.Eventually(t, func() bool { return peer.pushed() >= 4 }, 5*time.Second, 5*time.Millisecond)

	// It stops once both configs are set.
	m.SetCloudConfig(&notification.CloudConfig{APIKey: "key"})
	require.NoError(t, m.changeNotificationConfig(func() error { return nil }))
	time.Sleep(3 * hostSettle)
	before := peer.pushed()
	time.Sleep(10 * askInterval)
	assert.Equal(t, before, peer.pushed())
}

func TestSwarm_NodesFoundTogetherGetOneBroadcast(t *testing.T) {
	t.Chdir(t.TempDir())
	peers := map[string]*keyService{}
	var ips []net.IP
	for i := range 30 {
		ip := net.IPv4(10, 0, 0, byte(i+2))
		ips = append(ips, ip)
		peers[ip.String()+":7007"] = &keyService{host: container.Host{ID: ip.String(), ConfigVersions: true}}
	}
	require.NoError(t, os.MkdirAll("data", 0o755))
	require.NoError(t, os.WriteFile(notification.DefaultCloudConfigPath, []byte("apiKey: key\n"), 0o600))
	m := swarmOf(peers, nil, func() []net.IP { return ips })
	require.NoError(t, m.StartNotificationManager(t.Context(), false, 0, nil))

	total := func() (n int) {
		for _, p := range peers {
			n += p.pushed()
		}
		return n
	}
	require.Eventually(t, func() bool { return total() >= 30 }, 5*time.Second, 5*time.Millisecond)
	time.Sleep(3 * hostSettle)
	// A slow machine may split them once or twice, never into one round per node.
	assert.LessOrEqual(t, total(), 90)
}

// The first node updated in a swarm can hold the oldest config, and the others take
// whatever they are sent until they are updated too.
func TestSwarm_OldConfigIsNotSentToNodesWithoutVersions(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll("data", 0o755))
	require.NoError(t, os.WriteFile(notification.DefaultCloudConfigPath, []byte("apiKey: old\n"), 0o600))
	node := func(id string, versions bool) *keyService {
		return &keyService{key: "newest", host: container.Host{ID: id, ConfigVersions: versions}}
	}
	behind, updated := node("behind", false), node("updated", true)
	m := swarmOf(map[string]*keyService{"10.0.0.2:7007": behind, "10.0.0.3:7007": updated}, nil, func() []net.IP {
		return []net.IP{net.IPv4(10, 0, 0, 2), net.IPv4(10, 0, 0, 3)}
	})
	require.NoError(t, m.StartNotificationManager(t.Context(), false, 0, nil))

	require.Eventually(t, func() bool { return updated.pushed() > 0 }, 5*time.Second, 5*time.Millisecond)
	assert.Zero(t, behind.pushed())

	m.SetCloudConfig(&notification.CloudConfig{APIKey: "changed"})
	assert.Equal(t, "changed", behind.got(), "a change made now is newer than anything it has")
}

type restartedNode struct {
	stubService
	err error
}

func (r *restartedNode) FindContainer(context.Context, string, container.ContainerLabels) (container.Container, error) {
	return container.Container{ID: "abc"}, r.err
}

func TestSwarm_FindsANodeThatRestarted(t *testing.T) {
	services := map[string]*restartedNode{
		"10.0.0.2:7007": {stubService: stubService{host: container.Host{ID: "two"}}, err: status.Error(codes.Unavailable, "i/o timeout")},
		"10.0.0.3:7007": {stubService: stubService{host: container.Host{ID: "two"}}},
	}
	ip := net.IPv4(10, 0, 0, 2)
	m := swarmOf(nil, nil, func() []net.IP { return []net.IP{ip} })
	m.manager.(*SwarmClientManager).dial = func(endpoint string, _ tls.Certificate) (container.ClientService, io.Closer, error) {
		return services[endpoint], &closeCounter{}, nil
	}
	_, err := m.FindContainer("two", "abc", nil)
	assert.Equal(t, codes.Unavailable, status.Code(err), "it is down, and nowhere else")

	ip = net.IPv4(10, 0, 0, 3)
	found, err := m.FindContainer("two", "abc", nil)
	require.NoError(t, err)
	assert.Equal(t, "abc", found.Container.ID)
}
