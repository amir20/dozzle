package cli

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/alexflint/go-arg"
	"github.com/amir20/dozzle/internal/imagecheck"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

var Version = "head"

var validHostID = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

type Args struct {
	Addr                   string              `arg:"env:DOZZLE_ADDR" default:":8080" help:"sets host:port to bind for server. This is rarely needed inside a docker container."`
	Base                   string              `arg:"env:DOZZLE_BASE" default:"/" help:"sets the base for http router."`
	Hostname               string              `arg:"env:DOZZLE_HOSTNAME" help:"sets the hostname for display. This is useful with multiple Dozzle instances."`
	HostID                 string              `arg:"--host-id,env:DOZZLE_HOST_ID" help:"overrides the id Dozzle derives for this host. Only needed when the derived id collides with another host."`
	Level                  string              `arg:"env:DOZZLE_LEVEL" default:"info" help:"set Dozzle log level. Use debug for more logging."`
	AuthProvider           string              `arg:"--auth-provider,env:DOZZLE_AUTH_PROVIDER" default:"none" help:"sets the auth provider to use: none, simple, oidc or forward-proxy. github and google are aliases for simple."`
	AuthTTL                string              `arg:"--auth-ttl,env:DOZZLE_AUTH_TTL" default:"session" help:"sets the TTL for the auth token. Accepts duration values like 12h. Valid time units are s, m, h"`
	AuthHeaderUser         string              `arg:"--auth-header-user,env:DOZZLE_AUTH_HEADER_USER" default:"Remote-User" help:"sets the HTTP Header to use for username in Forward Proxy configuration."`
	AuthHeaderEmail        string              `arg:"--auth-header-email,env:DOZZLE_AUTH_HEADER_EMAIL" default:"Remote-Email" help:"sets the HTTP Header to use for email in Forward Proxy configuration."`
	AuthHeaderName         string              `arg:"--auth-header-name,env:DOZZLE_AUTH_HEADER_NAME" default:"Remote-Name" help:"sets the HTTP Header to use for name in Forward Proxy configuration."`
	AuthHeaderFilter       string              `arg:"--auth-header-filter,env:DOZZLE_AUTH_HEADER_FILTER" default:"Remote-Filter" help:"sets the HTTP Header to use for filtering in Forward Proxy configuration."`
	AuthHeaderRoles        string              `arg:"--auth-header-roles,env:DOZZLE_AUTH_HEADER_ROLES" default:"Remote-Roles" help:"sets the HTTP Header to use for roles in Forward Proxy configuration."`
	AuthLogoutUrl          string              `arg:"--auth-logout-url,env:DOZZLE_AUTH_LOGOUT_URL" help:"sets the Logout URL used with Forward Proxy. With the oidc auth provider it overrides the issuer's end_session_endpoint and is rarely needed."`
	AuthGithubClientID     string              `arg:"--auth-github-client-id,env:DOZZLE_AUTH_GITHUB_CLIENT_ID" help:"sets the GitHub OAuth app client id, enabling Sign in with GitHub for simple auth."`
	AuthGithubClientSecret string              `arg:"--auth-github-client-secret,env:DOZZLE_AUTH_GITHUB_CLIENT_SECRET" help:"sets the GitHub OAuth app client secret."`
	AuthOidcIssuer         string              `arg:"--auth-oidc-issuer,env:DOZZLE_AUTH_OIDC_ISSUER" help:"sets the OpenID Connect issuer URL, enabling SSO for simple auth. Works with Google, Keycloak, Pocket ID, Zitadel and Authentik."`
	AuthOidcClientID       string              `arg:"--auth-oidc-client-id,env:DOZZLE_AUTH_OIDC_CLIENT_ID" help:"sets the OpenID Connect client id."`
	AuthOidcClientSecret   string              `arg:"--auth-oidc-client-secret,env:DOZZLE_AUTH_OIDC_CLIENT_SECRET" help:"sets the OpenID Connect client secret."`
	AuthOidcName           string              `arg:"--auth-oidc-name,env:DOZZLE_AUTH_OIDC_NAME" default:"SSO" help:"sets the label shown on the OpenID Connect login button."`
	AuthOidcRolesClaim     string              `arg:"--auth-oidc-roles-claim,env:DOZZLE_AUTH_OIDC_ROLES_CLAIM" help:"sets the dot-separated claim path roles are read from with the oidc auth provider, replacing the default search of dozzle_roles, resource_access.<client-id>.roles and roles."`
	AuthOidcFiltersClaim   string              `arg:"--auth-oidc-filters-claim,env:DOZZLE_AUTH_OIDC_FILTERS_CLAIM" help:"sets the dot-separated claim path container filters are read from with the oidc auth provider, replacing the default search of dozzle_filters, resource_access.<client-id>.filters and filters."`
	AuthOidcScopes         string              `arg:"--auth-oidc-scopes,env:DOZZLE_AUTH_OIDC_SCOPES" help:"sets extra OpenID Connect scopes to request on top of openid, profile and email, separated by commas. Needed when the issuer only releases the roles claim for a custom scope, as Authelia does."`
	EnableActions          bool                `arg:"--enable-actions,env:DOZZLE_ENABLE_ACTIONS" default:"false" help:"enables essential actions on containers from the web interface. On an agent, false refuses them from any hub."`
	EnableShell            bool                `arg:"--enable-shell,env:DOZZLE_ENABLE_SHELL" default:"false" help:"enables shell access to containers from the web interface. On an agent, false refuses it from any hub."`
	ShellAllowedHosts      []string            `arg:"--shell-allowed-hosts,env:DOZZLE_SHELL_ALLOWED_HOSTS" help:"with no auth, also allows the shell on these hostnames, separated by commas. A leading dot allows any name ending in it, such as .example.com. Only list names you control."`
	AutoUpdate             string              `arg:"--auto-update,env:DOZZLE_AUTO_UPDATE" default:"" help:"updates Dozzle, and the containers set to update automatically, on a schedule: off, daily or weekly (Sunday). Requires --enable-actions."`
	AutoUpdateTime         string              `arg:"--auto-update-time,env:DOZZLE_AUTO_UPDATE_TIME" default:"" help:"sets the HH:MM, in server local time, that --auto-update runs at. Defaults to 03:00."`
	AutoCleanup            string              `arg:"--auto-cleanup,env:DOZZLE_AUTO_CLEANUP" default:"" help:"deletes unused images, stopped containers and build cache on every host on a schedule: off, daily or weekly (Sunday). Never volumes. Requires --enable-actions."`
	AutoCleanupTime        string              `arg:"--auto-cleanup-time,env:DOZZLE_AUTO_CLEANUP_TIME" default:"" help:"sets the HH:MM, in server local time, that --auto-cleanup runs at. Defaults to 04:00."`
	UpdateContainers       string              `arg:"--update-containers,env:DOZZLE_UPDATE_CONTAINERS" default:"" help:"sets which containers --auto-update updates besides Dozzle: off (Dozzle only), labelled (dev.dozzle.update=auto) or all (everything not labelled dev.dozzle.update=off). Defaults to labelled."`
	EnableMCP              bool                `arg:"--enable-mcp,env:DOZZLE_ENABLE_MCP" default:"false" help:"enables the MCP (Model Context Protocol) endpoint for LLM integration."`
	MCPToken               string              `arg:"--mcp-token,env:DOZZLE_MCP_TOKEN" help:"sets a static Bearer token /api/mcp accepts, for headless clients such as an MCP gateway. At least 32 characters. Works with --auth-provider simple or oidc; the token sees what --filter allows."`
	DisableAvatars         bool                `arg:"--disable-avatars,env:DOZZLE_DISABLE_AVATARS" default:"false" help:"disables avatars for authenticated users."`
	DisableSetupWizard     bool                `arg:"--disable-setup-wizard,env:DOZZLE_DISABLE_SETUP_WIZARD" default:"false" help:"stops the setup wizard from opening by itself on a fresh install."`
	FilterStrings          []string            `arg:"env:DOZZLE_FILTER,--filter,separate" help:"filters docker containers using Docker syntax."`
	Filter                 map[string][]string `arg:"-"`
	ReleaseCheckMode       string              `arg:"--release-check-mode,env:DOZZLE_RELEASE_CHECK_MODE" default:"automatic" help:"sets the release check mode. When manual, releases will not be automatically fetched."`
	ImageCheckMode         string              `arg:"--image-check-mode,env:DOZZLE_IMAGE_CHECK_MODE" help:"controls checking container registries for newer images (automatic, manual, off). Defaults to --release-check-mode."`
	ImageCheckInterval     time.Duration       `arg:"--image-check-interval,env:DOZZLE_IMAGE_CHECK_INTERVAL" default:"24h" help:"sets how often update_available alerts check registries for newer images, such as 6h. At least 1h."`
	RemoteHost             []string            `arg:"env:DOZZLE_REMOTE_HOST,--remote-host,separate" help:"list of hosts to connect remotely"`
	RemoteAgent            []string            `arg:"env:DOZZLE_REMOTE_AGENT,--remote-agent,separate" help:"list of agents to connect remotely"`
	NoAnalytics            bool                `arg:"--no-analytics,env:DOZZLE_NO_ANALYTICS" help:"disables anonymous analytics"`
	Mode                   string              `arg:"env:DOZZLE_MODE" default:"server" help:"sets the mode to run in (server, swarm or k8s)"`
	Timeout                time.Duration       `arg:"--timeout,env:DOZZLE_TIMEOUT" default:"10s" help:"sets the timeout for docker client"`
	Namespace              []string            `arg:"env:DOZZLE_NAMESPACE" help:"sets the namespace to use in k8s"`
	CertPath               string              `arg:"--cert,env:DOZZLE_CERT" default:"dozzle_cert.pem" help:"path to custom TLS certificate"`
	KeyPath                string              `arg:"--key,env:DOZZLE_KEY" default:"dozzle_key.pem" help:"path to custom TLS key"`
	Healthcheck            *HealthcheckCmd     `arg:"subcommand:healthcheck" help:"checks if the server is running"`
	Generate               *GenerateCmd        `arg:"subcommand:generate" help:"generates a configuration file for simple auth"`
	GenerateCerts          *GenerateCertsCmd   `arg:"subcommand:generate-certs" help:"generates a unique certificate and key for agent connections"`
	Agent                  *AgentCmd           `arg:"subcommand:agent" help:"starts the agent"`
	AgentTest              *AgentTestCmd       `arg:"subcommand:agent-test" help:"tests an agent"`
	SelfUpdate             *SelfUpdateCmd      `arg:"subcommand:self-update" help:"replaces a Dozzle container with one on its newer image (used internally by self-update)"`
	// SessionTTL is --auth-ttl parsed, zero for "session". Set by validateServer,
	// so only the server ever reads --auth-ttl.
	SessionTTL time.Duration `arg:"-"`
	Locked     Locked        `arg:"-"`
	// EnvAgents are the RemoteAgent entries from the flag or env var, before
	// dozzle.yml's were appended.
	EnvAgents []string `arg:"-"`
	// FileAgents are the RemoteAgent entries that came from dozzle.yml, i.e.
	// were added from the UI rather than by a flag or env var.
	FileAgents []string `arg:"-"`
	// PrivateAgents are the FileAgents that use the hub's private pair.
	PrivateAgents []string `arg:"-"`
}

type Runnable interface {
	Run(args Args, embeddedCerts embed.FS) error
}

func (Args) Version() string {
	return Version
}

func ParseArgs() (Args, any) {
	var args Args
	parser := arg.MustParse(&args)

	if _, err := zerolog.ParseLevel(args.Level); err != nil {
		parser.Fail("level should be one of trace, debug, info, warn, error, fatal or panic")
	}
	ConfigureLogger(args.Level)

	// The base is a chi routing pattern and a prefix other URLs are built by
	// concatenation, so it has to be normalized before either the server or
	// the healthcheck subcommand reads it.
	base, err := normalizeBase(args.Base)
	if err != nil {
		parser.Fail(err.Error())
	}
	args.Base = base

	// Before dozzle.yml, whose agents are matched against these and appended.
	for i, value := range args.RemoteAgent {
		args.RemoteAgent[i] = strings.TrimSpace(value)
	}

	// dozzle.yml only configures the server; subcommands never read it.
	if parser.Subcommand() == nil {
		loadConfigFile(&args)
	}

	filter, err := parseFilters(args.FilterStrings)
	if err != nil {
		parser.Fail(err.Error())
	}
	args.Filter = filter

	for i, value := range args.RemoteHost {
		args.RemoteHost[i] = strings.TrimSpace(value)
	}

	for i, value := range args.Namespace {
		args.Namespace[i] = strings.TrimSpace(value)
	}

	// Someone who already asked Dozzle not to fetch releases automatically has
	// expressed the same preference about outbound checks, so inherit it
	// unless they set this explicitly.
	if args.ImageCheckMode == "" {
		args.ImageCheckMode = args.ReleaseCheckMode
	}

	if _, err := imagecheck.ParseMode(args.ImageCheckMode); err != nil {
		parser.Fail(err.Error())
	}

	// Every check goes to the registry for every container, past the digest cache.
	if args.ImageCheckInterval < time.Hour {
		parser.Fail("image-check-interval should be at least 1h")
	}

	if err := applyFileBackedSecrets(&args, os.Getenv); err != nil {
		parser.Fail(err.Error())
	}

	// The host id is a path segment in every /api/hosts/{host}/... route, so a
	// slash or a space here would not fail loudly, it would just route nowhere.
	if args.HostID != "" && !validHostID.MatchString(args.HostID) {
		parser.Fail("host-id should only contain letters, numbers, dashes, underscores and dots")
	}

	// Subcommands share these flags but never run the server, so an agent is
	// not refused over a server setting it ignores.
	if parser.Subcommand() == nil {
		if err := args.validateServer(); err != nil {
			parser.Fail(err.Error())
		}
	}

	return args, parser.Subcommand()
}

// normalizeBase canonicalizes --base/DOZZLE_BASE to "/" or a path with a
// leading slash and no trailing one. The spellings it accepts are the ones a
// compose file produces: "foobar" without the slash, "/foobar/" with a
// trailing one, and "" when DOZZLE_BASE is interpolated from a variable that
// is not set, which overrides the "/" default. Unnormalized, the first and
// last panic in chi ("routing pattern must begin with '/'") after Dozzle has
// already connected to Docker, and a trailing slash double-slashes every URL
// built as base + "/...", the healthcheck's included.
func normalizeBase(base string) (string, error) {
	base = strings.TrimSpace(base)
	if strings.ContainsAny(base, " \t\r\n?#") {
		return "", fmt.Errorf("invalid base %q (expected a path like /foobar)", base)
	}
	if base == "" {
		return "/", nil
	}
	return path.Clean("/" + base), nil
}

// validateServer checks the settings only the server reads, so a bad one stops
// Dozzle before it connects to anything. It also resolves the auth provider
// aliases and parses --auth-ttl into SessionTTL.
func (args *Args) validateServer() error {
	// "github" and "google" are aliases for simple auth. OAuth is a second way to
	// prove you are one of the users in users.yml, not a provider of its own, but
	// they are the first thing someone reaches for, and hitting a fatal there is a
	// bad first five minutes.
	switch args.AuthProvider {
	case "github", "google":
		log.Debug().Str("alias", args.AuthProvider).Msg("Auth provider is an alias for simple")
		args.AuthProvider = "simple"
	case "none", "forward-proxy", "simple", "oidc":
	default:
		return fmt.Errorf("invalid auth provider %q (expected none, simple, oidc or forward-proxy)", args.AuthProvider)
	}

	args.SessionTTL = 0
	if args.AuthTTL != "session" {
		ttl, err := time.ParseDuration(args.AuthTTL)
		if err != nil {
			return fmt.Errorf("invalid auth ttl %q (expected session or a duration like 12h)", args.AuthTTL)
		}
		args.SessionTTL = ttl
	}

	switch args.Mode {
	case "server", "swarm", "k8s":
	default:
		return fmt.Errorf("invalid mode %q (expected server, swarm or k8s)", args.Mode)
	}

	switch args.ReleaseCheckMode {
	case "automatic", "manual":
	default:
		return fmt.Errorf("invalid release check mode %q (expected automatic or manual)", args.ReleaseCheckMode)
	}

	if args.AuthProvider == "oidc" {
		if args.AuthOidcIssuer == "" || args.AuthOidcClientID == "" || args.AuthOidcClientSecret == "" {
			return errors.New("--auth-oidc-issuer, --auth-oidc-client-id and --auth-oidc-client-secret are required with --auth-provider oidc")
		}
		// GitHub is not an OpenID Connect issuer and publishes no claims to read
		// roles from, so it cannot be a user database. Failing here beats a button
		// that signs nobody in.
		if args.AuthGithubClientID != "" || args.AuthGithubClientSecret != "" {
			return errors.New("--auth-github-client-id and --auth-github-client-secret cannot be used with --auth-provider oidc; use --auth-provider simple to sign users.yml users in with GitHub")
		}
	}

	if args.MCPToken != "" {
		if len(args.MCPToken) < 32 {
			return errors.New("--mcp-token must be at least 32 characters")
		}
		// The Authorization header is split on whitespace, so a token with a space
		// in it could never match.
		if strings.ContainsFunc(args.MCPToken, unicode.IsSpace) {
			return errors.New("--mcp-token must not contain whitespace")
		}
	}

	return nil
}

// parseFilters turns --filter and DOZZLE_FILTER entries into the map handed to
// Docker. DOZZLE_FILTER is comma separated and go-arg keeps the space after
// the comma, so "label=project=web, label=tier=frontend" arrives with a
// leading space on the second entry. Every other comma separated setting
// trims its entries; untrimmed here, the key was " label", which matches no
// container and fails silently, and a trailing comma left an empty entry
// that stopped Dozzle from starting. ParseContainerFilter already trims the
// per-user form of the same filter.
func parseFilters(values []string) (map[string][]string, error) {
	filter := make(map[string][]string)
	for _, value := range values {
		entry := strings.TrimSpace(value)
		if entry == "" {
			continue
		}
		key, val, ok := strings.Cut(entry, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, fmt.Errorf("each filter should be of the form key=value: %q", entry)
		}
		filter[key] = append(filter[key], strings.TrimSpace(val))
	}
	return filter, nil
}
