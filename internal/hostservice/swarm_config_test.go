package hostservice

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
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

func (p *swarmPeerClient) UpdateNotificationConfig(_ context.Context, subs []types.SubscriptionConfig, ds []types.DispatcherConfig, version *int64) error {
	h := p.node.SwarmNotificationHandler()
	return h.ApplyConfig(notification.RulesConfig, version, len(subs)+len(ds) == 0, func() error {
		return h.HandleNotificationConfig(subs, ds)
	})
}

func (p *swarmPeerClient) UpdateCloudConfig(_ context.Context, cc *types.CloudConfig, version *int64) error {
	h := p.node.SwarmNotificationHandler()
	if cc != nil {
		defer h.MergeUserRefSecret(cc.UserRefSecret)
	}
	return h.ApplyConfig(notification.CloudLinkConfig, version, cc == nil, func() error {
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

// A request can land on a node that has not received the rules yet. What it asks to
// change is not there, so the node must not send its empty config out as the newest.
func TestSwarm_ChangeOnNodeWithoutRulesKeepsThem(t *testing.T) {
	webhook, err := dispatcher.NewWebhookDispatcher("hook", "http://example.com", "", nil)
	require.NoError(t, err)

	tests := []struct {
		name    string
		change  func(n *swarmNode, rule, destination int) error
		wantErr bool
	}{
		{"delete rule", func(n *swarmNode, rule, _ int) error { return n.RemoveSubscription(rule) }, false},
		{"replace rule", func(n *swarmNode, rule, _ int) error {
			return n.ReplaceSubscription(&notification.Subscription{ID: rule, Name: "edited", ContainerExpression: "true", LogExpression: "true"})
		}, true},
		{"delete destination", func(n *swarmNode, _, destination int) error { return n.RemoveDispatcher(destination) }, false},
		{"delete cloud destination", func(n *swarmNode, _, _ int) error {
			link(n, "key")
			return n.RemoveDispatcher(0)
		}, false},
		{"update destination", func(n *swarmNode, _, destination int) error { return n.UpdateDispatcher(destination, webhook) }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
			addRule(t, a)
			addRule(t, a)
			destination, err := a.AddDispatcher(webhook)
			require.NoError(t, err)
			connect(a, b)

			err = tt.change(b, a.Subscriptions()[0].ID, destination)
			assert.Equal(t, tt.wantErr, err != nil, "%v", err)
			b.announce()
			settle(t, a, b)

			for name, n := range map[string]*swarmNode{"a": a, "b": b} {
				assert.Len(t, n.Subscriptions(), 2, name)
				assert.True(t, n.hasDispatcher(destination), name)
			}
		})
	}
}

// The delete saves an empty file, which must not pass for one edited by hand.
func TestSwarm_DeleteOnNodeThatLostItsRulesThenRestart(t *testing.T) {
	a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
	connect(a, b)
	addRule(t, a)
	settle(t, a, b)
	rule := b.Subscriptions()[0].ID

	require.NoError(t, os.Remove(filepath.Join(b.dir, "notifications.yml")))
	b = startNode(t, b.dir)
	require.NoError(t, b.RemoveSubscription(rule))

	b = startNode(t, b.dir)
	connect(a, b)
	b.announce()
	settle(t, a, b)
	assert.Len(t, a.Subscriptions(), 1)
	assert.Len(t, b.Subscriptions(), 1)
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

// A rule added between reading the version and the rules would go out under a version
// that is not its own.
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

func webhook(t *testing.T, name, url string, headers map[string]string) dispatcher.Dispatcher {
	t.Helper()
	d, err := dispatcher.NewWebhookDispatcher(name, url, "", headers)
	require.NoError(t, err)
	return d
}

// Of two changes made at once the newest stays, whole. The page on the other node still
// has the id of what it made, which must not name what the newest one made instead.
func TestSwarm_NewestOfTwoChangesAtOnceStays(t *testing.T) {
	a, b := startNode(t, t.TempDir()), startNode(t, t.TempDir())
	older, err := a.AddDispatcher(webhook(t, "a", "http://a", nil))
	require.NoError(t, err)
	newer, err := b.AddDispatcher(webhook(t, "b", "http://b", nil))
	require.NoError(t, err)
	require.NoError(t, b.AddSubscription(&notification.Subscription{Name: "rule", DispatcherID: newer, ContainerExpression: "true", LogExpression: "true"}))
	assert.NotEqual(t, older, newer)

	connect(a, b)
	a.announce()
	settle(t, a, b)
	for _, n := range []*swarmNode{a, b} {
		require.Len(t, n.Dispatchers(), 1)
		assert.Equal(t, newer, n.Dispatchers()[0].ID)
		require.Len(t, n.Subscriptions(), 1)
		assert.Equal(t, newer, n.Subscriptions()[0].DispatcherID)
	}
}
