package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var longSecret = strings.Repeat("s", minSharedSecret)

func TestSessionSecret(t *testing.T) {
	withPassword := map[string]*auth.User{"admin": {Password: "$2a$11$x"}, "bob": {Github: "bob"}}
	oauthOnly := map[string]*auth.User{"admin": {Github: "admin"}}
	tests := []struct {
		name  string
		args  Args
		users map[string]*auth.User
		same  bool
	}{
		{"swarm with passwords", Args{Mode: "swarm"}, withPassword, true},
		{"swarm with a GitHub secret", Args{Mode: "swarm", AuthGithubClientSecret: longSecret}, oauthOnly, true},
		{"swarm with an OIDC secret", Args{Mode: "swarm", AuthOidcClientSecret: longSecret}, nil, true},
		{"swarm with a guessable OIDC secret", Args{Mode: "swarm", AuthOidcClientSecret: "secret"}, nil, false},
		{"swarm with nothing private", Args{Mode: "swarm"}, oauthOnly, false},
		{"server", Args{Mode: "server", AuthOidcClientSecret: longSecret}, withPassword, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nodeA := sessionSecret(tt.args, t.TempDir(), tt.users)
			nodeB := sessionSecret(tt.args, t.TempDir(), tt.users)
			assert.Equal(t, tt.same, string(nodeA) == string(nodeB), "two nodes sign alike")
		})
	}
}

// Simple auth derives other keys, like the MCP one, from this secret alone, so
// each private input has to be in it.
func TestSessionSecretChangesWithEveryPrivateInput(t *testing.T) {
	seen := map[string]string{}
	for name, secret := range map[string][]byte{
		"password":       sessionSecret(Args{Mode: "swarm"}, "", map[string]*auth.User{"admin": {Password: "one"}}),
		"other password": sessionSecret(Args{Mode: "swarm"}, "", map[string]*auth.User{"admin": {Password: "two"}}),
		"github":         sessionSecret(Args{Mode: "swarm", AuthGithubClientSecret: longSecret}, "", nil),
		"oidc":           sessionSecret(Args{Mode: "swarm", AuthOidcClientSecret: longSecret}, "", nil),
	} {
		assert.Empty(t, seen[string(secret)], "%s signs like another setup", name)
		seen[string(secret)] = name
	}
}

// One node restarted after users.yml was edited, the other only reloaded it.
func TestSwarmNodesAgreeAfterUsersEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.yml")
	write := func(hash string, at time.Time) {
		require.NoError(t, os.WriteFile(path, []byte("users:\n  admin:\n    password: "+hash+"\n"), 0o600))
		require.NoError(t, os.Chtimes(path, at, at))
	}
	args := Args{Mode: "swarm", SessionTTL: time.Hour}
	start := func() auth.TokenAuthorizer {
		db, err := auth.ReadUsersFromFile(path)
		require.NoError(t, err)
		secretFrom := func(users map[string]*auth.User) []byte { return sessionSecret(args, "", users) }
		a := auth.NewSimpleAuth(db, args.SessionTTL, secretFrom(db.Users))
		a.DeriveSecret(secretFrom)
		return a
	}
	write("$2a$11$"+strings.Repeat("a", 53), time.Now().Add(-time.Hour))
	running := start()
	write("$2a$11$"+strings.Repeat("b", 53), time.Now().Add(time.Second))
	restarted := start()

	assert.Equal(t, restarted.DerivedKey("mcp"), running.DerivedKey("mcp"))
	token, err := restarted.SignToken(map[string]any{"username": "admin", "exp": time.Now().Add(time.Hour).Unix()})
	require.NoError(t, err)
	_, err = running.VerifyToken(token)
	assert.NoError(t, err)
}
