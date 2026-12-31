package hostservice

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/docker"
	"github.com/amir20/dozzle/internal/container/k8s"
	"github.com/amir20/dozzle/internal/migration"
	"github.com/amir20/dozzle/internal/notification"
	"github.com/amir20/dozzle/internal/notification/dispatcher"
	"github.com/amir20/dozzle/types"
	"github.com/rs/zerolog/log"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type HostUnavailableError struct {
	Host container.Host
	Err  error
}

func (h *HostUnavailableError) Error() string {
	return fmt.Sprintf("host %s unavailable: %v", h.Host.ID, h.Err)
}

type ClientManager interface {
	Find(id string) (container.ClientService, bool)
	List() []container.ClientService
	RetryAndList() ([]container.ClientService, []error)
	Subscribe(ctx context.Context, channel chan<- container.Host)
	Hosts(ctx context.Context) []container.Host
	LocalClientServices() []container.ClientService
}

// manyHostsServer is a ClientManager whose one client lists every host's
// containers (k8s), so a per-host listing has to be narrowed here.
type manyHostsServer interface {
	servesManyHosts()
}

type MultiHostService struct {
	manager             ClientManager
	timeout             time.Duration
	notificationManager *notification.Manager
	persister           *notification.Persister
	cloudNotifyFn       atomic.Pointer[func()]
	// agents is the manager when it can take agents while running, else nil.
	agents agentAdder
	// swarm is the manager when this is a swarm node, else nil.
	swarm *SwarmClientManager
	// configMu orders config pushes against RemoveAgent, so a broadcast that
	// listed an agent before it was removed cannot land after its config was
	// cleared and hand the removed agent the rules and cloud key back.
	configMu sync.Mutex
	// pushConfig asks for this node's config to be sent to every node again.
	pushConfig chan struct{}
	// findNodes asks for a look at which swarm nodes there are now.
	findNodes chan struct{}
}

func NewMultiHostService(manager ClientManager, timeout time.Duration) *MultiHostService {
	m := &MultiHostService{
		manager:    manager,
		timeout:    timeout,
		pushConfig: make(chan struct{}, 1),
		findNodes:  make(chan struct{}, 1),
	}
	m.agents, _ = manager.(agentAdder)
	m.swarm, _ = manager.(*SwarmClientManager)

	return m
}

func (m *MultiHostService) FindContainer(host string, id string, labels container.ContainerLabels) (*container.ContainerService, error) {
	client, ok := m.manager.Find(host)
	if !ok {
		return nil, fmt.Errorf("host %s not found", host)
	}
	find := func() (container.Container, error) {
		ctx, cancel := m.hostContext()
		defer cancel()
		return client.FindContainer(ctx, id, labels)
	}
	c, err := find()
	if m.swarm != nil && (status.Code(err) == codes.Unavailable || status.Code(err) == codes.DeadlineExceeded) {
		// A node whose Dozzle restarted has a new address, which is only looked up now
		// and then.
		m.manager.RetryAndList()
		if moved, ok := m.manager.Find(host); ok && moved != client {
			client = moved
			c, err = find()
		}
	}
	if err != nil {
		return nil, err
	}

	service := container.NewContainerService(client, c)
	service.Services = m
	return service, nil
}

// ErrHostNotFound is a host id no client answers to.
var ErrHostNotFound = errors.New("host not found")

// PruneHost deletes what opts picks on one host, and returns what that host can
// still reclaim, measured after the prune. A host that cannot prune (k8s)
// returns errors.ErrUnsupported, and so does an agent too old to know the call.
func (m *MultiHostService) PruneHost(ctx context.Context, host string, opts container.PruneOptions) (container.PruneResult, *container.Reclaimable, error) {
	client, ok := m.manager.Find(host)
	if !ok {
		return container.PruneResult{}, nil, fmt.Errorf("%w: %s", ErrHostNotFound, host)
	}
	pruner, ok := client.(container.HostPruner)
	if !ok {
		return container.PruneResult{}, nil, errors.ErrUnsupported
	}
	result, err := pruner.PruneHost(ctx, opts)
	if err != nil {
		return result, nil, err
	}
	h, err := client.Host(ctx)
	if err != nil {
		// the prune went through; only the new numbers are missing
		log.Warn().Err(err).Str("host", host).Msg("could not read reclaimable space after pruning")
		return result, nil, nil
	}
	return result, h.Reclaimable, nil
}

// ListReclaimable names the images and volumes a prune would delete on one host.
// A host that cannot prune returns errors.ErrUnsupported, as PruneHost does.
func (m *MultiHostService) ListReclaimable(ctx context.Context, host string) (container.ReclaimableItems, error) {
	client, ok := m.manager.Find(host)
	if !ok {
		return container.ReclaimableItems{}, fmt.Errorf("%w: %s", ErrHostNotFound, host)
	}
	lister, ok := client.(container.HostReclaimableLister)
	if !ok {
		return container.ReclaimableItems{}, errors.ErrUnsupported
	}
	return lister.ListReclaimable(ctx)
}

// hostContext bounds a call to one host by the timeout, except in k8s: there it
// waits on the cluster-wide list, which a large cluster can take longer to fill.
func (m *MultiHostService) hostContext() (context.Context, context.CancelFunc) {
	if _, ok := m.manager.(manyHostsServer); ok {
		return context.WithCancel(context.Background())
	}
	return context.WithTimeout(context.Background(), m.timeout)
}

func (m *MultiHostService) ListContainersForHost(host string, labels container.ContainerLabels) ([]container.Container, error) {
	client, ok := m.manager.Find(host)
	if !ok {
		return nil, fmt.Errorf("host %s not found", host)
	}
	ctx, cancel := m.hostContext()
	defer cancel()

	list, err := client.ListContainers(ctx, labels)
	if _, ok := m.manager.(manyHostsServer); ok && err == nil {
		list = slices.DeleteFunc(list, func(c container.Container) bool { return c.Host != host })
	}
	return list, err
}

func (m *MultiHostService) ListAllContainers(labels container.ContainerLabels) ([]container.Container, []error) {
	clients, errors := m.manager.RetryAndList()
	if _, ok := m.manager.(manyHostsServer); ok && len(clients) == 1 {
		// One client lists every host, so a failure blames none of them: nil
		// containers and the bare error tell the caller the whole list failed.
		// Unbounded, as a large cluster's list can outlast the timeout.
		list, err := clients[0].ListContainers(context.Background(), labels)
		if err != nil {
			return nil, []error{err}
		}
		return list, nil
	}

	type result struct {
		containers []container.Container
		err        error
	}

	results := make([]result, len(clients))
	var wg sync.WaitGroup
	for i, client := range clients {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
			defer cancel()

			list, err := client.ListContainers(ctx, labels)
			if err != nil {
				host, _ := client.Host(ctx)
				log.Debug().Err(err).Str("host", host.Name).Msg("error listing containers")
				host.Available = false
				results[i] = result{nil, &HostUnavailableError{Host: host, Err: err}}
				return
			}

			results[i] = result{list, nil}
		})
	}
	wg.Wait()

	containers := make([]container.Container, 0)
	for _, r := range results {
		if r.err != nil {
			errors = append(errors, r.err)
		} else {
			containers = append(containers, r.containers...)
		}
	}

	return containers, errors
}

func (m *MultiHostService) ListAllContainersFiltered(userLabels container.ContainerLabels, filter container.ContainerFilter) ([]container.Container, []error) {
	containers, err := m.ListAllContainers(userLabels)
	filtered := make([]container.Container, 0, len(containers))
	for _, container := range containers {
		if filter(&container) {
			filtered = append(filtered, container)
		}
	}
	return filtered, err
}

func (m *MultiHostService) SubscribeEventsAndStats(ctx context.Context, events chan<- container.ContainerEvent, stats chan<- container.ContainerStat) {
	m.followClients(ctx, func(client container.ClientService, _ bool) {
		client.SubscribeEvents(ctx, events)
		client.SubscribeStats(ctx, stats)
	})
}

func (m *MultiHostService) SubscribeContainersStarted(ctx context.Context, containers chan<- container.Container, filter container.ContainerFilter) {
	newContainers := make(chan container.Container)
	m.followClients(ctx, func(client container.ClientService, late bool) {
		client.SubscribeContainersStarted(ctx, newContainers)
		if !late {
			return
		}
		// A host that joins later is new to this subscriber along with everything
		// already running on it, so those count as started too.
		go func() {
			running, err := m.listLate(ctx, client)
			if err != nil {
				log.Debug().Err(err).Msg("could not list containers of a newly added host")
				return
			}
			for _, c := range running {
				if c.State != "running" {
					continue
				}
				select {
				case newContainers <- c:
				case <-ctx.Done():
					return
				}
			}
		}()
	})
	// newContainers is never closed: the stores sending into it drop their
	// subscription only after ctx ends, so a close would race their sends and panic.
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case container := <-newContainers:
				if filter(&container) {
					select {
					case containers <- container:
					case <-ctx.Done():
						return
					}
				}
			}
		}
	}()
}

// listLate lists a newly joined host for one subscriber, bounded by the timeout
// and by that subscriber's lifetime.
func (m *MultiHostService) listLate(ctx context.Context, client container.ClientService) ([]container.Container, error) {
	ctx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()
	return client.ListContainers(ctx, nil)
}

// followClients calls subscribe for every client now, then again for each client
// that becomes available later (an agent added from the UI, or one that was down
// at startup), with late set. Without it, a subscriber only ever sees the hosts
// that existed when it subscribed. Each client is handed over once.
func (m *MultiHostService) followClients(ctx context.Context, subscribe func(client container.ClientService, late bool)) {
	// Subscribe before listing, so a host added in between is not missed.
	hosts := make(chan container.Host, 8)
	m.manager.Subscribe(ctx, hosts)

	seen := map[container.ClientService]bool{}
	for _, client := range m.manager.List() {
		seen[client] = true
		subscribe(client, false)
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case host := <-hosts:
				if !host.Available || host.Removed {
					continue
				}
				client, ok := m.manager.Find(host.ID)
				if !ok {
					continue
				}
				// A re-keyed client is one already seen: its streams reopen on
				// their own, so subscribing again would deliver everything twice.
				if seen[client] {
					continue
				}
				seen[client] = true
				subscribe(client, true)
			}
		}
	}()
}

// agentAdder is a ClientManager that can take agents while running. Only the
// server-mode manager is one; swarm discovers its nodes itself.
type agentAdder interface {
	AddAgent(ctx context.Context, endpoint string, cert *tls.Certificate) (container.Host, error)
	RemoveAgent(endpoint string) error
	AgentHostID(endpoint string) string
}

var ErrAgentsUnsupported = errors.New("agents cannot be added in this mode")

// CanAddAgents reports whether AddAgent works in this mode.
func (m *MultiHostService) CanAddAgents() bool {
	return m.agents != nil
}

func (m *MultiHostService) AddAgent(ctx context.Context, endpoint string, cert *tls.Certificate) (container.Host, error) {
	if m.agents == nil {
		return container.Host{}, ErrAgentsUnsupported
	}
	return m.agents.AddAgent(ctx, endpoint, cert)
}

func (m *MultiHostService) RemoveAgent(endpoint string) error {
	if m.agents == nil {
		return ErrAgentsUnsupported
	}
	m.configMu.Lock()
	defer m.configMu.Unlock()
	m.clearAgentConfig(endpoint)
	return m.agents.RemoveAgent(endpoint)
}

// clearAgentConfig takes back the notification and cloud config the hub pushed
// to an agent, so it stops alerting and streaming to cloud once it is no longer
// served. Best effort: an agent that is down keeps what it had until restarted.
func (m *MultiHostService) clearAgentConfig(endpoint string) {
	id := m.agents.AgentHostID(endpoint)
	if id == "" {
		return
	}
	client, ok := m.manager.Find(id)
	if !ok {
		return
	}
	updater, ok := client.(NotificationConfigUpdater)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), min(m.timeout, 3*time.Second))
	defer cancel()
	if err := updater.UpdateNotificationConfig(ctx, nil, nil, m.persister.Version(notification.RulesConfig)); err != nil {
		log.Debug().Err(err).Str("endpoint", endpoint).Msg("could not clear notification config on removed agent")
	}
	if err := updater.UpdateCloudConfig(ctx, nil, m.persister.Version(notification.CloudLinkConfig)); err != nil {
		log.Debug().Err(err).Str("endpoint", endpoint).Msg("could not clear cloud config on removed agent")
	}
}

func (m *MultiHostService) AgentHostID(endpoint string) string {
	if m.agents == nil {
		return ""
	}
	return m.agents.AgentHostID(endpoint)
}

func (m *MultiHostService) Hosts() []container.Host {
	ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
	defer cancel()
	return m.manager.Hosts(ctx)
}

func (m *MultiHostService) LocalHost() (container.Host, error) {
	for _, host := range m.Hosts() {
		if host.Type == "local" {
			return host, nil
		}
	}
	// Swarm mode marks every host as "swarm" so the loop above never matches.
	// Fall back to the local docker client directly — its host ID is stable
	// per node and is what callers (cloud client instance ID, etc.) actually want.
	for _, client := range m.LocalClients() {
		return client.Host(), nil
	}
	return container.Host{}, fmt.Errorf("local host not found")
}

func (m *MultiHostService) SubscribeAvailableHosts(ctx context.Context, hosts chan<- container.Host) {
	m.manager.Subscribe(ctx, hosts)
}

// LocalClients is the engine client behind each of LocalClientServices.
func (m *MultiHostService) LocalClients() []container.Client {
	clients := make([]container.Client, 0)
	for _, service := range m.manager.LocalClientServices() {
		switch s := service.(type) {
		case *docker.Service:
			clients = append(clients, s.Client())
		case *k8s.Service:
			clients = append(clients, s.Client())
		}
	}
	return clients
}

func (m *MultiHostService) LocalClientServices() []container.ClientService {
	return m.manager.LocalClientServices()
}

// ClientServices returns every client this Dozzle serves — the local docker
// daemon, --remote-host daemons and --remote-agent agents alike. Unlike
// LocalClientServices it does not filter by client type, so a caller that needs
// the whole fleet (the cloud client) sees agents too.
//
// retry goes through the manager's RetryAndList. Server mode lists without
// dialing (agents that were down rejoin through RetryFailedHosts); swarm mode
// also looks up tasks.<service> and dials new tasks, up to the timeout — pass it
// on the periodic fan-out calls, not on per-container lookups.
func (m *MultiHostService) ClientServices(retry bool) []container.ClientService {
	if !retry {
		return m.manager.List()
	}
	services, _ := m.manager.RetryAndList()
	return services
}

func (m *MultiHostService) TotalClients() int {
	return len(m.manager.List())
}

// StartNotificationManager initializes and starts the notification manager
func (m *MultiHostService) StartNotificationManager(ctx context.Context, imageChecks bool, imageCheckInterval time.Duration, labels container.ContainerLabels) error {
	clients := m.manager.LocalClientServices()
	listener := notification.NewContainerLogListener(ctx, clients)
	statsListener := notification.NewContainerStatsListener(ctx, clients)
	eventListener := notification.NewContainerEventListener(ctx, clients)
	eventListener.ListenToUpdates(container.Updates, func() []container.ClientService { return m.ClientServices(false) })
	if imageChecks {
		eventListener.CheckForUpdates(imageCheckInterval, func(ctx context.Context) []container.ImageUpdate {
			containers, _ := m.ListAllContainers(labels)
			// Every swarm node runs this check and sees every container.
			if m.swarm != nil {
				containers = slices.DeleteFunc(containers, func(c container.Container) bool { return !m.swarm.checksHost(c.Host) })
			}
			return container.CheckImageUpdates(ctx, m, containers, true)
		})
	}
	m.notificationManager = notification.NewManager(listener, statsListener, eventListener)
	m.persister = &notification.Persister{
		Manager:          m.notificationManager,
		NotificationPath: notification.DefaultNotificationConfigPath,
		CloudPath:        notification.DefaultCloudConfigPath,
	}
	// Every swarm node pushes its config to the others, so they need to know
	// whose is newest.
	if m.swarm != nil {
		m.persister.VersionsPath = notification.DefaultVersionsPath
	}

	// Migrate old config format before loading (splits cloud into cloud.yml)
	migration.MigrateCloudConfig(m.persister.NotificationPath, m.persister.CloudPath)

	// Start first so matcher is available for LoadConfig
	if err := m.notificationManager.Start(); err != nil {
		return err
	}

	m.persister.Load()

	// Broadcast loaded config to any already-connected agents
	m.broadcastNotificationConfig()
	m.broadcastCloudConfig()

	// Re-broadcast when new agents connect so they receive the current config
	hostCh := make(chan container.Host, 1)
	m.manager.Subscribe(ctx, hostCh)
	// Swarm nodes only find each other when asked to. Without this a node nobody
	// opens the UI on is left out of every change, and a new one never gets the
	// config at all. A node found here arrives on hostCh.
	var tick, ask <-chan time.Time
	askUntil := time.Now().Add(time.Minute)
	if m.swarm != nil {
		tick = time.Tick(findNodesInterval)
		ask = time.Tick(askInterval)
		m.findNodesNow()
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick:
				m.manager.RetryAndList()
			case <-ask:
				if time.Now().After(askUntil) || (*m.persister.Version(notification.RulesConfig) != 0 && *m.persister.Version(notification.CloudLinkConfig) != 0) {
					ask = nil
					continue
				}
				m.broadcastNotificationConfig()
				m.broadcastCloudConfig()
			case <-m.findNodes:
				m.manager.RetryAndList()
			case <-m.pushConfig:
				// A node that just joined can reach us before we have looked it up.
				m.manager.RetryAndList()
				m.broadcastNotificationConfig()
				m.broadcastCloudConfig()
			case host := <-hostCh:
				if host.Available {
					log.Debug().Str("host", host.Name).Msg("New host available, broadcasting config")
					// Nodes found together arrive one by one, and each broadcast goes to all
					// of them.
					drainHosts(ctx, hostCh, hostSettle)
					m.broadcastNotificationConfig()
					m.broadcastCloudConfig()
				}
			}
		}
	}()

	return nil
}

// findNodesInterval is how long a swarm node can miss one that joined. Each round
// is one DNS lookup, plus a dial to any node not known yet. A var so tests need
// not wait.
var findNodesInterval = time.Minute

// askInterval is how often a node without a config asks the others for theirs in
// its first minute. They can miss the first time: with a healthcheck, a task is
// only in tasks.<service> once it is healthy, and until then they can't answer. A
// change made here meanwhile would replace the config of the whole swarm.
var askInterval = 5 * time.Second

// hostSettle is how long to wait for the rest of the nodes found together.
const hostSettle = 100 * time.Millisecond

func drainHosts(ctx context.Context, hosts <-chan container.Host, wait time.Duration) {
	settled := time.After(wait)
	for {
		select {
		case <-ctx.Done():
			return
		case <-settled:
			return
		case <-hosts:
		}
	}
}

// configTargets is who gets a config of this version. One nobody changed since
// versions exist can be older than what the others have, or be none at all. Other
// nodes then answer with theirs, which is also how a new node gets the config, but
// those not updated yet would take it over what they have.
func (m *MultiHostService) configTargets(version *int64) []container.ClientService {
	if m.swarm != nil && notification.Unversioned(*version) {
		return m.swarm.listWithVersions()
	}
	return m.manager.List()
}

// findNodesNow also runs after each change, so it reaches nodes this one has not
// met since it started. Outside a swarm agents are redialed on their own.
func (m *MultiHostService) findNodesNow() {
	if m.swarm == nil {
		return
	}
	select {
	case m.findNodes <- struct{}{}:
	default:
	}
}

// changeNotificationConfig broadcasts even when the save fails, so agents match what this server now runs.
func (m *MultiHostService) changeNotificationConfig(change func() error) error {
	changed := false
	err := m.persister.Change(notification.RulesConfig, func() (bool, error) {
		if err := change(); err != nil {
			return false, err
		}
		changed = true
		return true, m.persister.SaveNotifications()
	})
	if changed {
		m.broadcastNotificationConfig()
		m.findNodesNow()
	}
	return err
}

func (m *MultiHostService) changeCloudConfig(change func()) {
	_ = m.persister.Change(notification.CloudLinkConfig, func() (bool, error) {
		change()
		return true, nil
	})
	m.broadcastCloudConfig()
	m.findNodesNow()
}

// CloudConfig returns the current cloud config, or nil if not set.
// The persister only exists once StartNotificationManager has run. The shell reads
// this on every page render, so it is reachable before that and in modes that never
// start a notification manager at all; no persister means nothing is linked.
func (m *MultiHostService) CloudConfig() *notification.CloudConfig {
	if m.persister == nil {
		return nil
	}
	return m.persister.CloudConfig()
}

// SetCloudConfig sets the cloud config, creates the cloud dispatcher, and persists to disk.
func (m *MultiHostService) SetCloudConfig(cc *notification.CloudConfig) {
	m.changeCloudConfig(func() { m.persister.SetCloudConfig(cc) })
}

// SetCloudStreamLogs updates the bulk-log-streaming privacy flag on the cloud
// config, persists it, and broadcasts it.
//
// Agents connect to cloud themselves and stream their own logs, so the setting
// has to reach them: without the broadcast a user who turned streaming off saw
// it stop on the hub while every agent kept sending.
func (m *MultiHostService) SetCloudStreamLogs(enabled bool) {
	m.changeCloudConfig(func() { m.persister.SetCloudStreamLogs(enabled) })
}

// UserRefSecret is what to make chat references with: own, or in a swarm the one
// all nodes share. The first node somebody chats on gives them its own.
func (m *MultiHostService) UserRefSecret(own string) string {
	if m.persister == nil || m.swarm == nil || own == "" {
		return own
	}
	if m.persister.UserRefSecret() == "" {
		m.persister.MergeUserRefSecret(fmt.Sprintf("%d.%s", time.Now().UnixNano(), own))
		m.broadcastCloudConfig()
	}
	_, secret, _ := strings.Cut(m.persister.UserRefSecret(), ".")
	return secret
}

// ResetCloudDispatcherBreaker clears the cloud dispatcher's auth circuit breaker
// so notifications resume immediately once the key is known good again.
func (m *MultiHostService) ResetCloudDispatcherBreaker() {
	m.notificationManager.ResetCloudDispatcherBreaker()
}

// RemoveCloudConfig clears the cloud config, removes the cloud dispatcher, deletes the file,
// and broadcasts the change to all agents so they stop sending to cloud.
func (m *MultiHostService) RemoveCloudConfig() {
	m.changeCloudConfig(m.persister.RemoveCloudConfig)
}

// NotificationConfigUpdater is an interface for clients that support notification config updates
type NotificationConfigUpdater interface {
	UpdateNotificationConfig(ctx context.Context, subscriptions []types.SubscriptionConfig, dispatchers []types.DispatcherConfig, version *int64) error
	UpdateCloudConfig(ctx context.Context, cloudConfig *types.CloudConfig, version *int64) error
}

// sendConfig sends a config to everyone who gets this version, and returns how many that was.
func (m *MultiHostService) sendConfig(version *int64, send func(context.Context, NotificationConfigUpdater) error) int {
	count := 0
	var wg sync.WaitGroup
	for _, client := range m.configTargets(version) {
		if updater, ok := client.(NotificationConfigUpdater); ok {
			count++
			wg.Go(func() {
				ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
				defer cancel()
				if err := send(ctx, updater); err != nil {
					log.Error().Err(err).Msg("Failed to broadcast config to agent")
				}
			})
		}
	}
	wg.Wait()
	return count
}

// broadcastNotificationConfig sends current notification config to all agent clients
func (m *MultiHostService) broadcastNotificationConfig() {
	start := time.Now()
	// Held across read and send, so an older snapshot can never go out last.
	m.configMu.Lock()
	defer m.configMu.Unlock()
	var notifSubs []*notification.Subscription
	var notifDispatchers []notification.DispatcherConfig
	version := m.persister.ReadRules(func() {
		notifSubs = m.notificationManager.Subscriptions()
		notifDispatchers = m.notificationManager.Dispatchers()
	})

	subscriptions := make([]types.SubscriptionConfig, len(notifSubs))
	for i, sub := range notifSubs {
		subscriptions[i] = types.SubscriptionConfig{
			ID:                  sub.ID,
			Name:                sub.Name,
			Enabled:             sub.Enabled,
			DispatcherID:        sub.DispatcherID,
			LogExpression:       sub.LogExpression,
			ContainerExpression: sub.ContainerExpression,
			MetricExpression:    sub.MetricExpression,
			EventExpression:     sub.EventExpression,
			Cooldown:            sub.Cooldown,
			SampleWindow:        sub.SampleWindow,
			Immediate:           sub.Immediate,
		}
	}

	// Cloud dispatchers are excluded; cloud config is broadcast separately.
	dispatchers := make([]types.DispatcherConfig, 0, len(notifDispatchers))
	for _, d := range notifDispatchers {
		if d.Type == "cloud" {
			continue
		}
		dispatchers = append(dispatchers, types.DispatcherConfig{
			ID:       d.ID,
			Name:     d.Name,
			Type:     d.Type,
			URL:      d.URL,
			Template: d.Template,
			Headers:  d.Headers,
		})
	}

	m.sendConfig(version, func(ctx context.Context, updater NotificationConfigUpdater) error {
		return updater.UpdateNotificationConfig(ctx, subscriptions, dispatchers, version)
	})
	log.Debug().Dur("took", time.Since(start)).Msg("Broadcast notification config to agents")
}

// broadcastCloudConfig sends current cloud config to all agent clients
func (m *MultiHostService) broadcastCloudConfig() {
	m.configMu.Lock()
	defer m.configMu.Unlock()
	version := m.persister.Version(notification.CloudLinkConfig)
	ncc := m.persister.CloudConfig()

	var cc *types.CloudConfig
	if ncc != nil {
		cc = &types.CloudConfig{
			APIKey:        ncc.APIKey,
			Prefix:        ncc.Prefix,
			ExpiresAt:     ncc.ExpiresAt,
			StreamLogs:    ncc.StreamLogs,
			UserRefSecret: m.persister.UserRefSecret(),
		}
	}

	count := m.sendConfig(version, func(ctx context.Context, updater NotificationConfigUpdater) error {
		if client, ok := updater.(container.ClientService); ok && cc != nil && m.swarm != nil && m.swarm.isAgent(client) {
			// Agents serve no chat, so they don't get the secret for chat references.
			forAgent := *cc
			forAgent.UserRefSecret = ""
			return updater.UpdateCloudConfig(ctx, &forAgent, version)
		}
		return updater.UpdateCloudConfig(ctx, cc, version)
	})
	log.Debug().Int("agents", count).Bool("hasCloud", cc != nil).Msg("Broadcasted cloud config")
}

// SetCloudNotifyFunc registers a callback the agent server invokes after a
// peer broadcast so the local cloud client reconnects with the new API key.
func (m *MultiHostService) SetCloudNotifyFunc(fn func()) {
	m.cloudNotifyFn.Store(&fn)
}

func (m *MultiHostService) cloudNotify() {
	if fn := m.cloudNotifyFn.Load(); fn != nil {
		(*fn)()
	}
}

// SwarmNotificationHandler returns the agent-server handler for swarm replicas.
// Broadcasts persist to disk and update this replica's persister + cloud client.
func (m *MultiHostService) SwarmNotificationHandler() *swarmNotificationHandler {
	return &swarmNotificationHandler{
		Manager:   m.notificationManager,
		persister: m.persister,
		notify:    m.cloudNotify,
		push: func() {
			select {
			case m.pushConfig <- struct{}{}:
			default:
			}
		},
	}
}

type swarmNotificationHandler struct {
	*notification.Manager
	persister *notification.Persister
	notify    func()
	push      func()
}

// ApplyConfig keeps the newest config of the two. Either way this node then
// sends out its own: to correct a peer that is behind, such as one that just
// joined, or, after taking a newer one, so the older config it last sent is not
// what an agent gets replayed when it reconnects. Peers already on the same
// version do nothing, which ends the exchange.
func (h *swarmNotificationHandler) ApplyConfig(kind notification.ConfigKind, version *int64, empty bool, apply func() error) error {
	applied, stale, err := h.persister.ApplyNewer(kind, version, empty, apply)
	if applied || stale {
		h.push()
	}
	return err
}

func (h *swarmNotificationHandler) HandleNotificationConfig(subscriptions []types.SubscriptionConfig, dispatchers []types.DispatcherConfig) error {
	if err := h.Manager.HandleNotificationConfig(subscriptions, dispatchers); err != nil {
		return err
	}
	return h.persister.SaveNotifications()
}

// persister.SetCloudConfig calls applyCloudDispatcher → Manager.SetCloudDispatcher,
// and persister.RemoveCloudConfig calls Manager.ClearCloudDispatcher; we route
// through the persister so disk + manager stay in lockstep on every replica.
func (h *swarmNotificationHandler) SetCloudDispatcher(d dispatcher.Dispatcher) {
	cd, ok := d.(*dispatcher.CloudDispatcher)
	if !ok {
		log.Warn().Str("type", fmt.Sprintf("%T", d)).Msg("Cloud dispatcher type assertion failed in swarm handler, falling back to in-memory only")
		h.Manager.SetCloudDispatcher(d)
		return
	}
	cc := &notification.CloudConfig{
		APIKey:    cd.APIKey,
		Prefix:    cd.Prefix,
		ExpiresAt: cd.ExpiresAt,
	}
	h.persister.SetCloudConfig(cc)
	// SetCloudStreamLogs, which UpdateCloudConfig always calls next, wakes the
	// cloud client once the hub's streaming choice is back in place.
}

// SetCloudStreamLogs applies a peer replica's log-streaming choice. Routed
// through the persister like everything else here so disk and manager stay in
// lockstep across replicas.
func (h *swarmNotificationHandler) SetCloudStreamLogs(enabled *bool) {
	if enabled != nil {
		h.persister.SetCloudStreamLogs(*enabled)
	}
	h.notify()
}

// MergeUserRefSecret takes the secret for chat references from a peer, or sends it
// the one held here.
func (h *swarmNotificationHandler) MergeUserRefSecret(secret string) {
	if h.persister.MergeUserRefSecret(secret) {
		h.push()
	}
}

func (h *swarmNotificationHandler) ClearCloudDispatcher() {
	h.persister.RemoveCloudConfig()
	h.notify()
}

// newID is an id after the last one, which keeps lists in the order things were added.
// The gap is random: two swarm nodes that add something at once must not give two
// different things the same id.
func newID(last int) int {
	return last + 1 + rand.IntN(1<<16)
}

// AddSubscription adds a subscription to local manager and broadcasts to agents
func (m *MultiHostService) AddSubscription(sub *notification.Subscription) error {
	put := m.notificationManager.AddSubscription
	if m.swarm != nil {
		put = m.notificationManager.ReplaceSubscription
	}
	if err := m.persister.Change(notification.RulesConfig, func() (bool, error) {
		if m.swarm != nil {
			sub.ID = 0
			if all := m.notificationManager.Subscriptions(); len(all) > 0 {
				sub.ID = all[len(all)-1].ID
			}
			sub.ID = newID(sub.ID)
		}
		if err := put(sub); err != nil {
			return false, err
		}
		// Undo an add that never reached disk: a retried Save would otherwise leave
		// one live duplicate rule per attempt. Agents never saw it, so no broadcast.
		if err := m.persister.SaveNotifications(); err != nil {
			m.notificationManager.RemoveSubscription(sub.ID)
			return false, err
		}
		return true, nil
	}); err != nil {
		return err
	}
	m.broadcastNotificationConfig()
	m.findNodesNow()
	return nil
}

// hasSubscription and hasDispatcher keep a change to an unknown id from counting as one.
// A swarm node that just joined has no rules yet, and its empty config would become the
// newest and replace everyone's.
func (m *MultiHostService) hasSubscription(id int) bool {
	return slices.ContainsFunc(m.notificationManager.Subscriptions(), func(s *notification.Subscription) bool { return s.ID == id })
}

func (m *MultiHostService) hasDispatcher(id int) bool {
	return slices.ContainsFunc(m.notificationManager.Dispatchers(), func(d notification.DispatcherConfig) bool { return d.ID == id && d.Type != "cloud" })
}

// saveUnchanged is a delete of an id that is gone already: maybe an earlier try removed it
// and then failed to save.
func (m *MultiHostService) saveUnchanged() error {
	return m.persister.Change(notification.RulesConfig, func() (bool, error) { return false, m.persister.SaveNotifications() })
}

// RemoveSubscription removes a subscription from local manager and broadcasts to agents
func (m *MultiHostService) RemoveSubscription(id int) error {
	if !m.hasSubscription(id) {
		return m.saveUnchanged()
	}
	return m.changeNotificationConfig(func() error {
		m.notificationManager.RemoveSubscription(id)
		return nil
	})
}

// AddDispatcher adds a dispatcher and returns its auto-generated ID
func (m *MultiHostService) AddDispatcher(d dispatcher.Dispatcher) (int, error) {
	id := 0
	if err := m.persister.Change(notification.RulesConfig, func() (bool, error) {
		if m.swarm != nil {
			if all := m.notificationManager.Dispatchers(); len(all) > 0 {
				id = all[len(all)-1].ID
			}
			id = newID(id)
			m.notificationManager.UpdateDispatcher(id, d)
		} else {
			id = m.notificationManager.AddDispatcher(d)
		}
		// Same as AddSubscription: a retry must not leave duplicates behind.
		if err := m.persister.SaveNotifications(); err != nil {
			m.notificationManager.RemoveDispatcher(id)
			return false, err
		}
		return true, nil
	}); err != nil {
		return 0, err
	}
	m.broadcastNotificationConfig()
	m.findNodesNow()
	return id, nil
}

// UpdateDispatcher updates a dispatcher by ID
func (m *MultiHostService) UpdateDispatcher(id int, d dispatcher.Dispatcher) error {
	return m.changeNotificationConfig(func() error {
		if !m.hasDispatcher(id) {
			return errors.New("dispatcher not found")
		}
		m.notificationManager.UpdateDispatcher(id, d)
		return nil
	})
}

// RemoveDispatcher removes a dispatcher by ID
func (m *MultiHostService) RemoveDispatcher(id int) error {
	if !m.hasDispatcher(id) {
		return m.saveUnchanged()
	}
	return m.changeNotificationConfig(func() error {
		m.notificationManager.RemoveDispatcher(id)
		return nil
	})
}

// ReplaceSubscription replaces a subscription with new data
func (m *MultiHostService) ReplaceSubscription(sub *notification.Subscription) error {
	return m.changeNotificationConfig(func() error {
		if !m.hasSubscription(sub.ID) {
			return errors.New("subscription not found")
		}
		return m.notificationManager.ReplaceSubscription(sub)
	})
}

// UpdateSubscription updates a subscription with the provided fields
func (m *MultiHostService) UpdateSubscription(id int, updates map[string]any) error {
	return m.changeNotificationConfig(func() error { return m.notificationManager.UpdateSubscription(id, updates) })
}

// Subscriptions returns all subscriptions
func (m *MultiHostService) Subscriptions() []*notification.Subscription {
	if m.notificationManager == nil {
		return nil
	}
	return m.notificationManager.Subscriptions()
}

// Dispatchers returns all dispatchers
func (m *MultiHostService) Dispatchers() []notification.DispatcherConfig {
	if m.notificationManager == nil {
		return nil
	}
	return m.notificationManager.Dispatchers()
}

// NotificationStatsProvider is an interface for clients that can report notification stats
type NotificationStatsProvider interface {
	GetNotificationStats(ctx context.Context) ([]types.SubscriptionStats, error)
}

// FetchAgentNotificationStats fetches and aggregates notification stats from all agent clients
func (m *MultiHostService) FetchAgentNotificationStats() map[int]types.SubscriptionStats {
	// Collect providers
	var providers []NotificationStatsProvider
	for _, client := range m.manager.List() {
		if provider, ok := client.(NotificationStatsProvider); ok {
			providers = append(providers, provider)
		}
	}

	if len(providers) == 0 {
		return nil
	}

	// Fetch stats from all agents in parallel
	allStats := make([][]types.SubscriptionStats, len(providers))
	var wg sync.WaitGroup
	for i, provider := range providers {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
			defer cancel()
			stats, err := provider.GetNotificationStats(ctx)
			if err != nil {
				log.Debug().Err(err).Msg("Failed to fetch notification stats from agent")
				return
			}
			allStats[i] = stats
		})
	}
	wg.Wait()

	// Aggregate sequentially
	aggregated := make(map[int]types.SubscriptionStats)
	for _, stats := range allStats {
		for _, s := range stats {
			existing, ok := aggregated[s.SubscriptionID]
			if !ok {
				// Dedup container IDs from this agent
				seen := make(map[string]struct{}, len(s.TriggeredContainerIDs))
				deduped := make([]string, 0, len(s.TriggeredContainerIDs))
				for _, id := range s.TriggeredContainerIDs {
					if _, exists := seen[id]; !exists {
						seen[id] = struct{}{}
						deduped = append(deduped, id)
					}
				}
				s.TriggeredContainerIDs = deduped
				aggregated[s.SubscriptionID] = s
				continue
			}

			existing.TriggerCount += s.TriggerCount

			if s.LastTriggeredAt != nil && (existing.LastTriggeredAt == nil || s.LastTriggeredAt.After(*existing.LastTriggeredAt)) {
				existing.LastTriggeredAt = s.LastTriggeredAt
			}

			// Dedup container IDs across agents
			seen := make(map[string]struct{}, len(existing.TriggeredContainerIDs))
			for _, id := range existing.TriggeredContainerIDs {
				seen[id] = struct{}{}
			}
			for _, id := range s.TriggeredContainerIDs {
				if _, exists := seen[id]; !exists {
					seen[id] = struct{}{}
					existing.TriggeredContainerIDs = append(existing.TriggeredContainerIDs, id)
				}
			}
			aggregated[s.SubscriptionID] = existing
		}
	}

	return aggregated
}

// FollowRemovals records every container a host removes in records until ctx ends,
// hosts that join later included.
func (m *MultiHostService) FollowRemovals(ctx context.Context, records *container.RemovedRecords) {
	events := make(chan container.ContainerEvent, 64)
	named := container.WithoutStats(container.WithSubscriberName(ctx, "removed-containers"))
	m.followClients(ctx, func(client container.ClientService, _ bool) {
		client.SubscribeEvents(named, events)
	})
	go records.Follow(ctx, events, func(host string) map[string]bool {
		if host == "" {
			// a host that could not be listed only costs a ghost row
			containers, _ := m.ListAllContainers(nil)
			return container.RunningNames(containers)
		}
		containers, err := m.ListContainersForHost(host, nil)
		if err != nil {
			return nil
		}
		return container.RunningNames(containers)
	})
}

const appsRelistInterval = 10 * time.Minute

// FollowApps records the app of every container on every host in index until ctx
// ends, hosts that join later included.
func (m *MultiHostService) FollowApps(ctx context.Context, index *container.AppIndex) {
	events := make(chan container.ContainerEvent, 64)
	named := container.WithoutStats(container.WithSubscriberName(ctx, "app-index"))
	rememberAll := func() {
		// a host that could not be listed is caught when it joins again
		containers, _ := m.ListAllContainers(nil)
		index.Remember(containers)
	}
	m.followClients(ctx, func(client container.ClientService, late bool) {
		client.SubscribeEvents(named, events)
		if late {
			go rememberAll()
		}
	})
	go rememberAll()
	go func() {
		// catches what started while an agent's stream was down
		ticker := time.NewTicker(appsRelistInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				go rememberAll()
			case event := <-events:
				switch {
				case event.Name != "start" && event.Name != "create":
				case event.Container != nil && event.Container.Host != "":
					index.Remember([]container.Container{*event.Container})
				default:
					if started, err := m.FindContainer(event.Host, event.ActorID, nil); err == nil {
						index.Remember([]container.Container{started.Container})
					}
				}
			}
		}
	}()
}
