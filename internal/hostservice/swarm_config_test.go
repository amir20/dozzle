package hostservice

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/notification"
	"github.com/amir20/dozzle/internal/notification/dispatcher"
	"github.com/amir20/dozzle/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// swarmNode is one Dozzle of a swarm, with its own data directory.
type swarmNode struct {
	*MultiHostService
	dir string
}

// swarmPeerClient stands in for the connection to another node, down to what its
// agent server does with a config.
type swarmPeerClient struct {
	container.ClientService
	node *swarmNode
}

func (p *swarmPeerClient) UpdateNotificationConfig(_ context.Context, subs []types.SubscriptionConfig, ds []types.DispatcherConfig, version *int64, seen map[string]int64) error {
	h := p.node.SwarmNotificationHandler()
	return h.ApplyConfig(notification.RulesConfig, version, seen, len(subs)+len(ds) == 0, func() error {
		return h.HandleNotificationConfig(subs, ds)
	})
}

func (p *swarmPeerClient) UpdateCloudConfig(_ context.Context, cc *types.CloudConfig, version *int64) error {
	h := p.node.SwarmNotificationHandler()
	if cc != nil {
		defer h.MergeUserRefSecret(cc.UserRefSecret)
	}
	return h.ApplyConfig(notification.CloudLinkConfig, version, nil, cc == nil, func() error {
		if cc == nil {
			h.ClearCloudDispatcher()
			return nil
		}
		d, err := dispatcher.NewCloudDispatcher("Dozzle Cloud", cc.APIKey, cc.Prefix, cc.ExpiresAt)
		if err != nil {
			return err
		}
		h.SetCloudDispatcher(d)
		h.SetCloudStreamLogs(cc.StreamLogs)
		return nil
	})
}

// startNode starts a node on dir, so starting twice on one dir is a restart.
func startNode(t *testing.T, dir string) *swarmNode {
	t.Helper()
	nm := notification.NewManager(
		notification.NewContainerLogListener(t.Context(), nil),
		notification.NewContainerStatsListener(t.Context(), nil),
		notification.NewContainerEventListener(t.Context(), nil),
	)
	n := &swarmNode{MultiHostService: NewMultiHostService(&SwarmClientManager{
		agentManager: managerWith(nil),
		lookup:       func(string) ([]net.IP, error) { return nil, errors.New("the tests connect nodes themselves") },
	}, 0), dir: dir}
	n.timeout = time.Second
	n.notificationManager = nm
	n.persister = &notification.Persister{
		Manager:          nm,
		NotificationPath: filepath.Join(dir, "notifications.yml"),
		CloudPath:        filepath.Join(dir, "cloud.yml"),
		VersionsPath:     filepath.Join(dir, "config-versions.yml"),
		NodeID:           dir,
	}
	n.persister.Load()
	return n
}

func connect(nodes ...*swarmNode) {
	for _, n := range nodes {
		n.sendTo(nodes...)
	}
}

func (n *swarmNode) sendTo(nodes ...*swarmNode) {
	manager := n.manager.(*SwarmClientManager)
	manager.clients, manager.peers = map[string]container.ClientService{}, map[string]swarmPeer{}
	for _, other := range nodes {
		if other != n {
			manager.clients[other.dir] = &swarmPeerClient{node: other}
			manager.peers[other.dir] = swarmPeer{configVersions: true}
		}
	}
}

// outsideSwarm makes n a server whose agents are swarm nodes.
func (n *swarmNode) outsideSwarm() {
	n.swarm = nil
	n.persister.VersionsPath = ""
}

// settle answers every push the nodes asked for, and fails if they never stop.
func settle(t *testing.T, nodes ...*swarmNode) {
	t.Helper()
	for range 20 {
		busy := false
		for _, n := range nodes {
			select {
			case <-n.pushConfig:
				busy = true
				n.broadcastNotificationConfig()
				n.broadcastCloudConfig()
			default:
			}
		}
		if !busy {
			return
		}
	}
	t.Fatal("nodes keep answering each other")
}

func (n *swarmNode) announce() {
	n.broadcastNotificationConfig()
	n.broadcastCloudConfig()
}

func (n *swarmNode) key() string {
	if cc := n.CloudConfig(); cc != nil {
		return cc.APIKey
	}
	return ""
}

func addRule(t *testing.T, n *swarmNode) {
	t.Helper()
	require.NoError(t, n.AddSubscription(&notification.Subscription{Name: "rule", Enabled: true, ContainerExpression: "true", LogExpression: "true"}))
}

func link(n *swarmNode, key string) { n.SetCloudConfig(&notification.CloudConfig{APIKey: key}) }

// The node that joins speaks first in each case: it is the one a visitor lands on.
func TestSwarm_JoiningNodeTakesNewestConfig(t *testing.T) {
	tests := []struct {
		name string
		// away happens while node b is gone; rejoin picks the data it comes back with.
		away      func(t *testing.T, a *swarmNode)
		fresh     bool
		wantKey   string
		wantRules int
	}{
		{"new node with no data", func(*testing.T, *swarmNode) {}, true, "first", 1},
		{"relinked while away", func(_ *testing.T, a *swarmNode) { link(a, "second") }, false, "second", 1},
		{"unlinked while away", func(_ *testing.T, a *swarmNode) { a.RemoveCloudConfig() }, false, "", 1},
		{"rule added while away", func(t *testing.T, a *swarmNode) { addRule(t, a) }, false, "first", 2},
		{"last rule deleted while away", func(t *testing.T, a *swarmNode) {
			require.NoError(t, a.RemoveSubscription(a.Subscriptions()[0].ID))
		}, false, "first", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
			connect(a, b)
			link(a, "first")
			addRule(t, a)
			settle(t, a, b)
			require.Equal(t, "first", b.key())
			require.Len(t, b.Subscriptions(), 1)

			connect(a)
			tt.away(t, a)
			dir := b.dir
			if tt.fresh {
				dir = t.TempDir()
			}
			b = startNode(t, dir)
			connect(a, b)
			b.announce()
			settle(t, a, b)

			for name, n := range map[string]*swarmNode{"a": a, "b": b, "a restarted": startNode(t, a.dir), "b restarted": startNode(t, b.dir)} {
				assert.Equal(t, tt.wantKey, n.key(), name)
				assert.Len(t, n.Subscriptions(), tt.wantRules, name)
			}
		})
	}
}

// Files written before versions existed beat a node with nothing, and the first
// change after the upgrade beats both.
func TestSwarm_ConfigFromBeforeVersions(t *testing.T) {
	old := startNode(t, t.TempDir())
	old.persister.VersionsPath = ""
	link(old, "old")
	addRule(t, old)

	a, b := startNode(t, old.dir), startNode(t, t.TempDir())
	connect(a, b)
	b.announce()
	settle(t, a, b)
	assert.Equal(t, "old", a.key())
	assert.Equal(t, "old", b.key())
	assert.Len(t, b.Subscriptions(), 1)

	link(b, "new")
	settle(t, a, b)
	assert.Equal(t, "new", a.key())
}

// Nodes the old behaviour left disagreeing must agree after upgrading, without
// anyone touching the settings.
func TestSwarm_NodesSplitBeforeVersionsAgree(t *testing.T) {
	var nodes []*swarmNode
	for i, key := range []string{"one", "three", "two"} {
		old := startNode(t, t.TempDir())
		old.persister.VersionsPath = ""
		link(old, key)
		require.NoError(t, old.AddSubscription(&notification.Subscription{Name: key, ContainerExpression: "true", LogExpression: "true"}))
		saved := time.Now().Add(time.Duration(-10*((i+1)%3)) * time.Hour)
		for _, f := range []string{"cloud.yml", "notifications.yml"} {
			require.NoError(t, os.Chtimes(filepath.Join(old.dir, f), saved, saved))
		}
		nodes = append(nodes, startNode(t, old.dir))
	}
	connect(nodes...)
	for _, n := range nodes {
		n.announce()
		settle(t, nodes...)
	}
	for _, n := range nodes {
		assert.Equal(t, "two", n.key(), "the config saved last wins")
		require.Len(t, n.Subscriptions(), 1)
		assert.Equal(t, "two", n.Subscriptions()[0].Name)
	}
}

// notifications.yml can be edited by hand and picked up on a restart.
func TestSwarm_HandEditedRulesSpread(t *testing.T) {
	a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
	connect(a, b)
	addRule(t, a)
	settle(t, a, b)

	path := filepath.Join(b.dir, "notifications.yml")
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(string(content), "name: rule", "name: edited", 1)), 0o600))
	b = startNode(t, b.dir)
	connect(a, b)
	a.announce()
	settle(t, a, b)
	require.Len(t, a.Subscriptions(), 1)
	assert.Equal(t, "edited", a.Subscriptions()[0].Name)
	assert.Equal(t, "edited", b.Subscriptions()[0].Name)
}

// A peer that sends no version is a node not updated yet. It wins until someone
// changes a setting on an updated one.
func TestSwarm_PeerWithoutVersions(t *testing.T) {
	a := startNode(t, t.TempDir())
	peer := &swarmPeerClient{node: a}
	for _, key := range []string{"one", "two", "three"} {
		require.NoError(t, peer.UpdateCloudConfig(t.Context(), &types.CloudConfig{APIKey: key}, nil))
		assert.Equal(t, key, a.key())
	}
	require.NoError(t, peer.UpdateCloudConfig(t.Context(), nil, nil))
	assert.Equal(t, "three", a.key(), "a node that just joined clears nothing")

	link(a, "mine")
	require.NoError(t, peer.UpdateCloudConfig(t.Context(), &types.CloudConfig{APIKey: "stale"}, nil))
	assert.Equal(t, "mine", a.key())
}

// A server outside the swarm can have one of its nodes as an agent. It is obeyed
// on that node only, and until the swarm changes something: it sends its config
// on every reconnect, an empty one included.
func TestSwarm_ServerAheadOfSwarmStaysOnItsNode(t *testing.T) {
	server := startNode(t, t.TempDir())
	server.outsideSwarm()
	a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
	connect(a, b)
	server.sendTo(a)
	link(a, "swarm")
	settle(t, a, b)

	link(server, "server")
	settle(t, a, b)
	assert.Equal(t, "server", a.key())
	assert.Equal(t, "swarm", b.key())

	a = startNode(t, a.dir)
	connect(a, b)
	a.announce()
	settle(t, a, b)
	assert.Equal(t, "server", a.key(), "still there after a restart")
	assert.Equal(t, "swarm", b.key(), "and still not spread")

	server.sendTo(a)
	server.RemoveCloudConfig()
	settle(t, a, b)
	assert.Empty(t, a.key())
	assert.Equal(t, "swarm", b.key())

	link(b, "newer")
	settle(t, a, b)
	assert.Equal(t, "newer", a.key())
}

// A change that never reached disk is gone after a restart, so the node must come
// back as the one that is behind.
func TestSwarm_FailedSaveIsRepairedByPeer(t *testing.T) {
	a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
	connect(a, b)
	link(a, "first")
	addRule(t, a)
	settle(t, a, b)

	for _, f := range []string{"cloud.yml", "notifications.yml"} {
		require.NoError(t, os.Chmod(filepath.Join(a.dir, f), 0o400))
	}
	link(a, "second")
	require.ErrorIs(t, a.UpdateSubscription(a.Subscriptions()[0].ID, map[string]any{"enabled": false}), notification.ErrSave)
	settle(t, a, b)
	require.Equal(t, "second", b.key())

	for _, f := range []string{"cloud.yml", "notifications.yml"} {
		require.NoError(t, os.Chmod(filepath.Join(a.dir, f), 0o600))
	}
	a = startNode(t, a.dir)
	require.Equal(t, "first", a.key(), "the save must really have failed")
	connect(a, b)
	a.announce()
	settle(t, a, b)
	for _, n := range []*swarmNode{a, b} {
		assert.Equal(t, "second", n.key())
		assert.False(t, n.Subscriptions()[0].Enabled)
	}
}

// Losing a file, or not being able to read it, is not a change, so the other
// nodes give it back.
func TestSwarm_LostFilesComeBack(t *testing.T) {
	for name, lose := range map[string]func(string) error{
		"removed":    os.Remove,
		"unreadable": func(path string) error { return os.Chmod(path, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
			connect(a, b)
			link(a, "first")
			addRule(t, a)
			settle(t, a, b)

			for _, f := range []string{"cloud.yml", "notifications.yml"} {
				require.NoError(t, lose(filepath.Join(b.dir, f)))
			}
			b = startNode(t, b.dir)
			require.Empty(t, b.Subscriptions())
			connect(a, b)
			b.announce()
			settle(t, a, b)
			for _, n := range []*swarmNode{a, b} {
				assert.Equal(t, "first", n.key())
				assert.Len(t, n.Subscriptions(), 1)
			}
		})
	}
}

// Changes on both nodes at once, each crossing the other's broadcast, must not
// leave one node with the older config under the newer version.
func TestSwarm_ConcurrentChangesAgree(t *testing.T) {
	a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
	connect(a, b)
	for i := range 25 {
		var wg sync.WaitGroup
		for _, n := range []*swarmNode{a, b} {
			wg.Go(func() { link(n, fmt.Sprintf("%s-%d", filepath.Base(filepath.Dir(n.dir))+filepath.Base(n.dir), i)) })
		}
		wg.Wait()
		settle(t, a, b)
		require.Equal(t, a.key(), b.key(), "round %d", i)
	}
}

// A connection between nodes that drops and reopens replays what was last sent
// over it, which can be older than what the other node has by now.
func TestSwarm_ReplayDoesNotUndoNewerConfig(t *testing.T) {
	a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
	connect(a, b)
	link(a, "first")
	replayed := a.persister.Version(notification.CloudLinkConfig)
	link(b, "second")
	settle(t, a, b)

	require.NoError(t, (&swarmPeerClient{node: b}).UpdateCloudConfig(t.Context(), &types.CloudConfig{APIKey: "first"}, replayed))
	settle(t, a, b)
	assert.Equal(t, "second", a.key())
	assert.Equal(t, "second", b.key())
}

// A chat reference made on one node has to match on every other, or the thread is
// only found again from the node it began on.
func TestSwarm_ChatSecretIsShared(t *testing.T) {
	a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
	connect(a, b)
	link(a, "first")
	settle(t, a, b)

	assert.Equal(t, "aa", a.UserRefSecret("aa"))
	settle(t, a, b)
	assert.Equal(t, "aa", b.UserRefSecret("bb"))
	assert.Equal(t, "aa", startNode(t, b.dir).UserRefSecret("bb"), "after a restart")
	b.SetCloudStreamLogs(false)
	settle(t, a, b)

	link(b, "second")
	settle(t, a, b)
	assert.Equal(t, "second", a.key())
	assert.Equal(t, "aa", a.UserRefSecret("cc"), "after linking again")
	assert.Equal(t, "aa", b.UserRefSecret("bb"))

	server := startNode(t, t.TempDir())
	server.outsideSwarm()
	link(server, "server")
	assert.Equal(t, "aa", server.UserRefSecret("aa"))
	assert.Empty(t, server.persister.UserRefSecret(), "outside a swarm it stays in its own file")
}

func TestSwarm_AgentsDoNotGetTheChatSecret(t *testing.T) {
	a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
	connect(a, b)
	agent := &configService{}
	a.manager.(*SwarmClientManager).agentManager = managerWith(map[string]container.ClientService{"agent": agent})
	link(a, "key")
	a.UserRefSecret("aa")
	settle(t, a, b)
	require.NotNil(t, agent.cloud)
	assert.Equal(t, "key", agent.cloud.APIKey)
	assert.Empty(t, agent.cloud.UserRefSecret)
	assert.Equal(t, "aa", b.UserRefSecret("bb"), "the other node still gets it")
}

// A node can hold the current link without the secret, after an update from a
// version that drops it, and then shares its own. The one in use stays.
func TestSwarm_OldestChatSecretWins(t *testing.T) {
	a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
	connect(a, b)
	link(a, "key")
	settle(t, a, b)
	connect(a)
	connect(b)
	assert.Equal(t, "aa", a.UserRefSecret("aa"))
	assert.Equal(t, "bb", b.UserRefSecret("bb"))

	connect(a, b)
	b.announce()
	settle(t, a, b)
	assert.Equal(t, "aa", a.UserRefSecret("cc"))
	assert.Equal(t, "aa", b.UserRefSecret("cc"))

	// c was away while the others linked again, and comes back with the old link.
	c := startNode(t, t.TempDir())
	connect(a, b, c)
	c.announce()
	a.announce()
	settle(t, a, b, c)
	require.Equal(t, "aa", c.UserRefSecret("dd"))
	connect(a, b)
	a.RemoveCloudConfig()
	settle(t, a, b)
	link(b, "again")
	settle(t, a, b)
	assert.Equal(t, "aa", b.UserRefSecret("bb"), "threads are back after linking again")
	c = startNode(t, c.dir)
	connect(a, b, c)
	c.announce()
	settle(t, a, b, c)
	for _, n := range []*swarmNode{a, b, c} {
		assert.Equal(t, "again", n.key())
		assert.Equal(t, "aa", n.UserRefSecret("ee"))
	}
}

func ruleNames(n *swarmNode) []string {
	var names []string
	for _, s := range n.Subscriptions() {
		names = append(names, s.Name)
	}
	slices.Sort(names)
	return names
}

func add(t *testing.T, n *swarmNode, name string, target int) *notification.Subscription {
	t.Helper()
	sub := &notification.Subscription{Name: name, DispatcherID: target, ContainerExpression: "true", LogExpression: "true"}
	require.NoError(t, n.AddSubscription(sub))
	return sub
}

// Several people can add rules on several nodes before any of them hears of the
// others, more than one each.
func TestSwarm_RulesAddedAtOnceAreAllKept(t *testing.T) {
	for _, count := range []int{2, 3} {
		var nodes []*swarmNode
		for range count {
			nodes = append(nodes, startNode(t, t.TempDir()))
		}
		connect(nodes...)
		add(t, nodes[0], "before", 0)
		settle(t, nodes...)

		want := []string{"before"}
		for round := range 5 {
			for _, n := range nodes {
				connect(n)
			}
			for i, n := range nodes {
				for j := range 2 {
					name := fmt.Sprintf("%d-%d-%d", round, i, j)
					add(t, n, name, 0)
					want = append(want, name)
				}
			}
			connect(nodes...)
			for _, n := range nodes {
				n.announce()
			}
			settle(t, nodes...)
			slices.Sort(want)
			for _, n := range nodes {
				require.Equal(t, want, ruleNames(n), "%d nodes, round %d", count, round)
				require.Equal(t, want, ruleNames(startNode(t, n.dir)), "after a restart")
			}
		}
	}
}

// The same with the nodes connected and answering each other meanwhile, so rules are
// added while configs are read, sent and taken.
func TestSwarm_RulesAddedWhileConnectedAreAllKept(t *testing.T) {
	for round := range 10 {
		nodes := []*swarmNode{startNode(t, t.TempDir()), startNode(t, t.TempDir()), startNode(t, t.TempDir())}
		connect(nodes...)
		stop := make(chan struct{})
		var answering, adding sync.WaitGroup
		var want []string
		for i, n := range nodes {
			answering.Go(func() {
				for {
					select {
					case <-stop:
						return
					case <-n.pushConfig:
						n.broadcastNotificationConfig()
					}
				}
			})
			for j := range 3 {
				want = append(want, fmt.Sprintf("%d-%d", i, j))
			}
			adding.Go(func() {
				for j := range 3 {
					assert.NoError(t, n.AddSubscription(&notification.Subscription{Name: fmt.Sprintf("%d-%d", i, j), ContainerExpression: "true", LogExpression: "true"}))
				}
			})
		}
		adding.Wait()
		close(stop)
		answering.Wait()
		settle(t, nodes...)
		for _, n := range nodes {
			require.Equal(t, want, ruleNames(n), "round %d", round)
		}
	}
}

// A rule added between reading the version and the rules would go out under a version
// that says it is not there, and be added twice.
func TestSwarm_RulesHoldStillWhileRead(t *testing.T) {
	n := startNode(t, t.TempDir())
	added := make(chan struct{})
	n.persister.ReadRules(func() {
		go func() {
			defer close(added)
			assert.NoError(t, n.AddSubscription(&notification.Subscription{Name: "rule", ContainerExpression: "true", LogExpression: "true"}))
		}()
		time.Sleep(50 * time.Millisecond)
		assert.Empty(t, n.Subscriptions())
	})
	<-added
	assert.Len(t, n.Subscriptions(), 1)
}

// Adding again must not bring back a rule that was deleted, or touch what the other
// node made under the same id.
func TestSwarm_AddingAgainStaysOutOfTheWay(t *testing.T) {
	split := func(t *testing.T) (a, b *swarmNode, join func()) {
		a, b = startNode(t, t.TempDir()), startNode(t, t.TempDir())
		return a, b, func() {
			connect(a, b)
			a.announce()
			b.announce()
			settle(t, a, b)
			require.Equal(t, ruleNames(a), ruleNames(b))
		}
	}

	t.Run("deleted before the nodes met", func(t *testing.T) {
		a, b, join := split(t)
		sub := add(t, a, "deleted", 0)
		require.NoError(t, a.RemoveSubscription(sub.ID))
		add(t, b, "kept", 0)
		join()
		assert.Equal(t, []string{"kept"}, ruleNames(a))
	})

	t.Run("deleted on the other node", func(t *testing.T) {
		a, b, join := split(t)
		add(t, a, "deleted", 0)
		join()
		require.NoError(t, b.RemoveSubscription(b.Subscriptions()[0].ID))
		settle(t, a, b)
		assert.Empty(t, a.Subscriptions())
		assert.Empty(t, b.Subscriptions())
	})

	t.Run("rule keeps its destination", func(t *testing.T) {
		a, b, join := split(t)
		for _, n := range []struct {
			node *swarmNode
			name string
		}{{a, "a"}, {b, "b"}} {
			d, err := dispatcher.NewWebhookDispatcher(n.name, "http://"+n.name, "", nil)
			require.NoError(t, err)
			id, err := n.node.AddDispatcher(d)
			require.NoError(t, err)
			add(t, n.node, n.name, id)
		}
		join()
		require.Equal(t, []string{"a", "b"}, ruleNames(a))
		for _, n := range []*swarmNode{a, b} {
			for _, s := range n.Subscriptions() {
				for _, d := range n.Dispatchers() {
					if d.ID == s.DispatcherID {
						assert.Equal(t, s.Name, d.Name)
					}
				}
			}
		}
	})
}

func webhook(t *testing.T, name, url string, headers map[string]string) dispatcher.Dispatcher {
	t.Helper()
	d, err := dispatcher.NewWebhookDispatcher(name, url, "", headers)
	require.NoError(t, err)
	return d
}

func TestSwarm_RuleAddedAgainKeepsAChangedDestination(t *testing.T) {
	a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
	connect(a, b)
	var id int
	for _, token := range []string{"one", "two"} {
		var err error
		id, err = a.AddDispatcher(webhook(t, "same", "http://same", map[string]string{"token": token}))
		require.NoError(t, err)
	}
	settle(t, a, b)

	connect(a)
	connect(b)
	add(t, a, "rule", id)
	require.NoError(t, b.UpdateDispatcher(id, webhook(t, "renamed", "http://same", nil)))
	connect(a, b)
	b.announce()
	settle(t, a, b)
	for _, n := range []*swarmNode{a, b} {
		require.Len(t, n.Subscriptions(), 1)
		assert.Equal(t, id, n.Subscriptions()[0].DispatcherID)
	}
}

// Each rule has to stay with the destination of whoever made it.
func TestSwarm_RulesKeepTheirOwnOfTwoDestinationsWithOneName(t *testing.T) {
	a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
	connect(a)
	connect(b)
	for url, n := range map[string]*swarmNode{"http://a": a, "http://b": b} {
		id, err := n.AddDispatcher(webhook(t, "Slack", url, nil))
		require.NoError(t, err)
		add(t, n, url, id)
	}
	connect(a, b)
	a.announce()
	b.announce()
	settle(t, a, b)
	for _, n := range []*swarmNode{a, b} {
		urls := map[int]string{}
		for _, d := range n.Dispatchers() {
			urls[d.ID] = d.URL
		}
		require.Len(t, n.Subscriptions(), 2)
		for _, s := range n.Subscriptions() {
			assert.Equal(t, s.Name, urls[s.DispatcherID])
		}
	}
}

// The page keeps the id it got when it made the destination, and can add the rule,
// or change either one, through another node.
func TestSwarm_IDsStayTheSameWhenNodesMeet(t *testing.T) {
	a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
	ids := map[string]int{}
	for url, n := range map[string]*swarmNode{"http://a": a, "http://b": b} {
		id, err := n.AddDispatcher(webhook(t, "Slack", url, nil))
		require.NoError(t, err)
		ids[url] = id
	}
	connect(a, b)
	a.announce()
	b.announce()
	settle(t, a, b)
	mine := add(t, b, "mine", ids["http://a"])
	other := add(t, a, "other", ids["http://b"])
	settle(t, a, b)
	for _, n := range []*swarmNode{a, b} {
		urls := map[int]string{}
		for _, d := range n.Dispatchers() {
			urls[d.ID] = d.URL
		}
		assert.Equal(t, map[int]string{ids["http://a"]: "http://a", ids["http://b"]: "http://b"}, urls)
		for _, s := range n.Subscriptions() {
			assert.Equal(t, map[int]string{mine.ID: "http://a", other.ID: "http://b"}[s.ID], urls[s.DispatcherID], s.Name)
		}
	}
}
