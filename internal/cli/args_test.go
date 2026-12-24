package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/alexflint/go-arg"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parseFlags(t *testing.T, argv ...string) (Args, error) {
	t.Helper()
	var args Args
	p, err := arg.NewParser(arg.Config{}, &args)
	require.NoError(t, err)
	return args, p.Parse(argv)
}

func TestTypedFlags(t *testing.T) {
	args, err := parseFlags(t)
	require.NoError(t, err)
	assert.Equal(t, 10*time.Second, args.Timeout)

	args, err = parseFlags(t, "--timeout", "3s")
	require.NoError(t, err)
	assert.Equal(t, 3*time.Second, args.Timeout)

	// Parsed by validateServer, not go-arg, so subcommands never refuse it.
	_, err = parseFlags(t, "--auth-ttl", "forever")
	assert.NoError(t, err)

	_, err = parseFlags(t, "--timeout", "soon")
	assert.Error(t, err)
}

func TestValidateServer(t *testing.T) {
	valid := func() Args {
		return Args{AuthProvider: "none", AuthTTL: "session", Mode: "server", ReleaseCheckMode: "automatic"}
	}

	tests := []struct {
		name    string
		modify  func(*Args)
		wantErr string
	}{
		{name: "defaults", modify: func(a *Args) {}},
		{name: "k8s mode", modify: func(a *Args) { a.Mode = "k8s" }},
		{name: "bad auth ttl", modify: func(a *Args) { a.AuthTTL = "forever" }, wantErr: `invalid auth ttl "forever"`},
		{name: "bad mode", modify: func(a *Args) { a.Mode = "cluster" }, wantErr: `invalid mode "cluster"`},
		{name: "bad provider", modify: func(a *Args) { a.AuthProvider = "ldap" }, wantErr: `invalid auth provider "ldap"`},
		{name: "bad release check", modify: func(a *Args) { a.ReleaseCheckMode = "never" }, wantErr: `invalid release check mode "never"`},
		{
			name:    "oidc missing client",
			modify:  func(a *Args) { a.AuthProvider = "oidc"; a.AuthOidcIssuer = "https://id.example.com" },
			wantErr: "are required with --auth-provider oidc",
		},
		{
			name: "oidc with github",
			modify: func(a *Args) {
				a.AuthProvider = "oidc"
				a.AuthOidcIssuer, a.AuthOidcClientID, a.AuthOidcClientSecret = "https://id.example.com", "id", "secret"
				a.AuthGithubClientID = "gh"
			},
			wantErr: "cannot be used with --auth-provider oidc",
		},
		{name: "short mcp token", modify: func(a *Args) { a.MCPToken = "short" }, wantErr: "at least 32 characters"},
		{name: "mcp token with space", modify: func(a *Args) { a.MCPToken = strings.Repeat("a", 32) + " b" }, wantErr: "must not contain whitespace"},
		{name: "good mcp token", modify: func(a *Args) { a.MCPToken = strings.Repeat("a", 32) }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := valid()
			tt.modify(&args)
			err := args.validateServer()
			if tt.wantErr == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}

func TestValidateServerParsesSessionTTL(t *testing.T) {
	args := Args{AuthProvider: "none", AuthTTL: "12h", Mode: "server", ReleaseCheckMode: "automatic"}
	require.NoError(t, args.validateServer())
	assert.Equal(t, 12*time.Hour, args.SessionTTL)

	args.AuthTTL = "session"
	require.NoError(t, args.validateServer())
	assert.Equal(t, time.Duration(0), args.SessionTTL)
}

func TestValidateServerResolvesAliases(t *testing.T) {
	for _, alias := range []string{"github", "google"} {
		args := Args{AuthProvider: alias, AuthTTL: "session", Mode: "server", ReleaseCheckMode: "manual"}
		require.NoError(t, args.validateServer())
		assert.Equal(t, "simple", args.AuthProvider)
	}
}

func TestNormalizeBase(t *testing.T) {
	tests := []struct {
		base string
		want string
	}{
		{base: "/", want: "/"},
		{base: "/foobar", want: "/foobar"},
		{base: "/foobar/", want: "/foobar"},
		{base: "foobar", want: "/foobar"},
		{base: "foobar/", want: "/foobar"},
		{base: "", want: "/"},
		{base: "  /foobar  ", want: "/foobar"},
		{base: "//foobar", want: "/foobar"},
		{base: "/a/b/", want: "/a/b"},
	}
	for _, tt := range tests {
		got, err := normalizeBase(tt.base)
		require.NoError(t, err, tt.base)
		assert.Equal(t, tt.want, got, tt.base)
	}

	for _, base := range []string{"/foo bar", "/foobar?x=1", "/foobar#top"} {
		_, err := normalizeBase(base)
		assert.ErrorContains(t, err, "invalid base", base)
	}
}

func TestParseFiltersTrimsSpaces(t *testing.T) {
	// DOZZLE_FILTER is comma separated, and go-arg keeps the space after the
	// comma: "label=project=web, label=tier=frontend" arrives as two entries,
	// the second with a leading space. Untrimmed, its key is " label", which
	// matches no container and fails silently.
	filter, err := parseFilters([]string{"label=project=web", " label=tier=frontend"})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{
		"label": {"project=web", "tier=frontend"},
	}, filter)

	// A trailing comma in the env var leaves an empty entry, which used to
	// stop Dozzle from starting at all.
	filter, err = parseFilters([]string{"label=color", ""})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"label": {"color"}}, filter)

	_, err = parseFilters([]string{"label"})
	assert.ErrorContains(t, err, "key=value")
}
