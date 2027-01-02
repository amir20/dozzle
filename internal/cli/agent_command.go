package cli

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/amir20/dozzle/internal/cloud"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/agent"
	"github.com/amir20/dozzle/internal/container/docker"
	"github.com/amir20/dozzle/internal/hostservice"
	"github.com/amir20/dozzle/internal/imagecheck"
	"github.com/amir20/dozzle/internal/notification"
	"github.com/amir20/dozzle/internal/notification/dispatcher"
	"github.com/amir20/dozzle/internal/utils"
	"github.com/amir20/dozzle/internal/web"
	"github.com/amir20/dozzle/types"
	"github.com/rs/zerolog/log"
)

type AgentCmd struct {
	Addr string `arg:"--agent-addr,env:DOZZLE_AGENT_ADDR" default:":7007" help:"sets the host:port to bind for the agent"`
}

// agentRestrictions reads --enable-actions and --enable-shell the way an agent
// means them. Left unset, the hub decides, as it always has. Set to false, the
// agent refuses those requests from any hub. True is the same as unset: the hub
// still has to turn them on.
func agentRestrictions(args Args, argv []string, lookupEnv func(string) (string, bool)) agent.Restrictions {
	return agent.Restrictions{
		DisableActions: setByOperator(argv, lookupEnv, "enable-actions", "DOZZLE_ENABLE_ACTIONS") && !args.EnableActions,
		DisableShell:   setByOperator(argv, lookupEnv, "enable-shell", "DOZZLE_ENABLE_SHELL") && !args.EnableShell,
	}
}

// persistingNotificationHandler wraps a notification manager and saves config to disk after updates
type persistingNotificationHandler struct {
	manager     *notification.Manager
	configPath  string
	cloudConfig atomic.Pointer[notification.CloudConfig]
	onCloudSet  func()

	applyMu sync.Mutex
	// swarmVersion is, per notification.ConfigKind, the version of the config in
	// use when a swarm node sent it, else 0.
	swarmVersion [2]int64
}

// CloudConfig returns the agent's currently active cloud config, or nil if
// none has been pushed by the main server / loaded from disk.
func (h *persistingNotificationHandler) CloudConfig() *notification.CloudConfig {
	return h.cloudConfig.Load()
}

func (h *persistingNotificationHandler) setCloudConfig(cc *notification.CloudConfig) {
	h.cloudConfig.Store(cc)
}

func (h *persistingNotificationHandler) GetNotificationStats() []types.SubscriptionStats {
	return h.manager.GetNotificationStats()
}

// ApplyConfig takes what the hub sends, except a config older than one a swarm
// node sent since this agent started: that comes from a node of the swarm that
// just joined or was away. What the agent held before it started says nothing,
// since it can have been moved to another hub.
func (h *persistingNotificationHandler) ApplyConfig(kind notification.ConfigKind, version *int64, _ bool, apply func() error) error {
	h.applyMu.Lock()
	defer h.applyMu.Unlock()
	incoming := int64(0)
	if version != nil && *version >= 0 {
		if *version < h.swarmVersion[kind] {
			log.Info().Msg("Ignored an older config from a swarm node; if this agent moved to another swarm, restart it")
			return nil
		}
		incoming = *version
	}
	if err := apply(); err != nil {
		return err
	}
	h.swarmVersion[kind] = incoming
	return nil
}

func (h *persistingNotificationHandler) HandleNotificationConfig(subscriptions []types.SubscriptionConfig, dispatchers []types.DispatcherConfig) error {
	// Update the manager
	if err := h.manager.HandleNotificationConfig(subscriptions, dispatchers); err != nil {
		return err
	}

	// Save to disk
	if err := os.MkdirAll("./data", 0755); err != nil {
		return fmt.Errorf("failed to create data directory: %w", err)
	}

	if err := utils.WriteFile(h.configPath, h.manager.WriteConfig); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}

	log.Debug().Str("path", h.configPath).Msg("Saved notification config to disk")
	return nil
}

// SetCloudStreamLogs applies the hub's log-streaming choice to this agent's own
// cloud client. The agent streams its logs to cloud itself rather than through
// the hub, so without this a user who turned streaming off saw it stop on the
// hub while every agent kept sending.
func (h *persistingNotificationHandler) SetCloudStreamLogs(enabled *bool) {
	cc := h.cloudConfig.Load()
	if cc == nil {
		return
	}
	updated := *cc
	updated.StreamLogs = enabled
	h.cloudConfig.Store(&updated)
	h.persistCloudConfig(updated)
	if h.onCloudSet != nil {
		h.onCloudSet()
	}
}

func (h *persistingNotificationHandler) SetCloudDispatcher(d dispatcher.Dispatcher) {
	h.manager.SetCloudDispatcher(d)

	// Persist cloud config to disk so it survives agent restarts
	cd, ok := d.(*dispatcher.CloudDispatcher)
	if !ok {
		log.Warn().Str("type", fmt.Sprintf("%T", d)).Msg("Cloud dispatcher type assertion failed, cannot persist")
		return
	}
	cc := notification.CloudConfig{
		APIKey:    cd.APIKey,
		Prefix:    cd.Prefix,
		ExpiresAt: cd.ExpiresAt,
	}
	// Left to SetCloudStreamLogs, which UpdateCloudConfig always calls next, to
	// wake the cloud client: until then the stored config has lost the hub's
	// streaming choice, and acting on it would redial for nothing.
	h.cloudConfig.Store(&cc)
	h.persistCloudConfig(cc)
}

// persistCloudConfig writes cloud.yml so the setting survives an agent restart.
func (h *persistingNotificationHandler) persistCloudConfig(cc notification.CloudConfig) {
	if err := os.MkdirAll("./data", 0755); err != nil {
		log.Error().Err(err).Msg("Could not create data directory for cloud config")
		return
	}
	if err := utils.WriteSecretFile("./data/cloud.yml", func(w io.Writer) error {
		return notification.WriteCloudConfig(w, cc)
	}); err != nil {
		log.Error().Err(err).Msg("Could not write cloud.yml on agent")
	} else {
		log.Debug().Msg("Persisted cloud.yml on agent")
	}
}

func (h *persistingNotificationHandler) ClearCloudDispatcher() {
	h.manager.ClearCloudDispatcher()
	h.cloudConfig.Store(nil)
	if h.onCloudSet != nil {
		h.onCloudSet()
	}
	if err := os.Remove("./data/cloud.yml"); err != nil && !os.IsNotExist(err) {
		log.Error().Err(err).Msg("Could not remove cloud.yml on agent")
	}
}

// agentToolDeps is what an agent's own cloud connection works with.
func agentToolDeps(args Args, hs web.HostService) cloud.ToolDeps {
	return cloud.ToolDeps{
		EnableActions:  false, // agents don't host action tools today
		ImageCheckMode: imagecheck.Mode(args.ImageCheckMode),
		HostService:    hs,
		Principal:      cloud.APIKeyPrincipal(args.Filter),
		// The server in front of this agent leaves its containers' configs to it.
		ConfigHostService: hs,
		// Its logs and stats too. hs alone can't stream stats: a stat has no host
		// until cloudHostService stamps one on it.
		StreamHostService: newStreamHostService("agent", hs),
	}
}

func (a *AgentCmd) Run(args Args, embeddedCerts embed.FS) error {
	if args.Mode != "server" {
		return fmt.Errorf("agent command is only available in server mode")
	}
	client, err := docker.NewLocalClient(args.Hostname, container.NewHostIDResolver(args.HostID))
	if err != nil {
		return fmt.Errorf("failed to create docker client: %w", err)
	}
	certs, err := ReadCertificates(embeddedCerts, args.CertPath, args.KeyPath)
	if err != nil {
		return fmt.Errorf("failed to read certificates: %w", err)
	}
	if !CustomCert(args.CertPath, args.KeyPath) {
		log.Warn().Str("addr", args.Agent.Addr).Msg("Agent is using the built-in certificate, which ships in every Dozzle image. Anyone who can reach this port can read logs, exec into containers, and start, stop, remove or update them. Keep the port on a private network, or run `dozzle generate-certs` and give the hub and agent their own pair.")
	}

	listener, err := net.Listen("tcp", args.Agent.Addr)
	if err != nil {
		return fmt.Errorf("failed to listen: %w", err)
	}
	const agentAddrFile = "/tmp/dozzle-agent.addr"
	if err := os.WriteFile(agentAddrFile, []byte(args.Agent.Addr), 0644); err != nil {
		return fmt.Errorf("failed to write agent address file: %w", err)
	}
	go StartEvent(args, "", client, "agent")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Create shared client service (single Store for both agent server and notifications)
	clientService := docker.NewService(client, args.Filter)

	// Create notification manager using the shared client service
	const notificationConfigPath = "./data/notifications.yml"
	clients := []container.ClientService{clientService}
	notificationManager := notification.NewManager(
		notification.NewContainerLogListener(ctx, clients),
		notification.NewContainerStatsListener(ctx, clients),
		notification.NewContainerEventListener(ctx, clients),
	)

	// Start first so matcher is available for LoadConfig
	if err := notificationManager.Start(); err != nil {
		return fmt.Errorf("failed to start notification manager: %w", err)
	}

	// Load existing notification config if available
	if file, err := os.Open(notificationConfigPath); err == nil {
		if err := notificationManager.LoadConfig(file); err != nil {
			log.Warn().Err(err).Msg("Failed to load notification config, starting fresh")
		} else {
			log.Info().Str("path", notificationConfigPath).Msg("Loaded notification config from disk")
		}
		file.Close()
	}

	// Create handler that wraps manager and persists config to disk
	notificationHandler := &persistingNotificationHandler{
		manager:    notificationManager,
		configPath: notificationConfigPath,
	}

	// Load cloud config if available
	if file, err := os.Open("./data/cloud.yml"); err == nil {
		cc, err := notification.LoadCloudConfig(file)
		file.Close()
		if err != nil {
			log.Warn().Err(err).Msg("Failed to load cloud config on agent")
		} else {
			d, err := dispatcher.NewCloudDispatcher("Dozzle Cloud", cc.APIKey, cc.Prefix, cc.ExpiresAt)
			if err != nil {
				log.Error().Err(err).Msg("Failed to create cloud dispatcher on agent")
			} else {
				notificationManager.SetCloudDispatcher(d)
				notificationHandler.setCloudConfig(&cc)
				log.Info().Msg("Loaded cloud config from disk")
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Warn().Err(err).Msg("Could not open cloud config on agent")
	}

	// Create a single-host MultiHostService so the cloud client has a
	// HostService for tool execution (list_containers, fetch_logs, etc.).
	agentManager := hostservice.NewRetriableClientManager(nil, nil, args.Timeout, certs, clientService)
	agentHostService := hostservice.NewMultiHostService(agentManager, args.Timeout)

	// Cloud gRPC client — connects directly to Dozzle Cloud with this agent's
	// own host ID as instance_id, so log streaming and tool dispatch happen
	// here instead of funneling through the main server.
	var instanceID, swarmClusterID string
	if h, err := agentHostService.LocalHost(); err == nil {
		instanceID = h.ID
		swarmClusterID = h.SwarmClusterID
	}
	apiKeyFunc := func() string {
		if cc := notificationHandler.CloudConfig(); cc != nil {
			return cc.APIKey
		}
		return ""
	}
	cloudClient := cloud.NewClient(apiKeyFunc, instanceID, args.Version(), agentToolDeps(args, agentHostService))
	// An agent is always an agent, whatever the hub in front of it is running as.
	cloudClient.SetDeployment("agent", swarmClusterID)
	cloudClient.SetStreamLogsFunc(func() bool {
		cc := notificationHandler.CloudConfig()
		return cc != nil && cc.StreamLogsEnabled()
	})
	notificationHandler.onCloudSet = cloudClient.Refresh
	cloudDone := make(chan struct{})
	go func() {
		defer close(cloudDone)
		cloudClient.Run(ctx)
	}()
	if apiKeyFunc() != "" {
		cloudClient.Notify()
	}

	// Create agent server using the same shared client service
	restrictions := agentRestrictions(args, os.Args[1:], os.LookupEnv)
	if restrictions.DisableActions || restrictions.DisableShell {
		log.Info().Bool("actions", !restrictions.DisableActions).Bool("shell", !restrictions.DisableShell).Msg("Agent restrictions in effect")
	}
	server, err := agent.NewServer(clientService, certs, args.Version(), notificationHandler, restrictions)
	if err != nil {
		return fmt.Errorf("failed to create agent server: %w", err)
	}
	go func() {
		log.Info().Msgf("Dozzle agent version %s", args.Version())
		log.Info().Msgf("Agent listening on %s", listener.Addr().String())

		if err := server.Serve(listener); err != nil {
			log.Error().Err(err).Msg("failed to serve")
		}
	}()
	<-ctx.Done()
	stop()
	log.Info().Msg("Shutting down agent")
	server.Stop()
	log.Debug().Str("file", agentAddrFile).Msg("Removing agent address file")
	os.Remove(agentAddrFile)
	// Has been saying goodbye to Cloud since the signal, so this rarely waits.
	select {
	case <-cloudDone:
	case <-time.After(2 * time.Second):
	}
	return nil
}
