// Package oauth is the OAuth 2.1 authorization server MCP clients sign in
// through.
//
// Dozzle is its own authorization server rather than pointing clients at the
// configured IdP. A client registers itself here, the user approves it on a
// consent page after signing in however the instance is configured (password,
// GitHub or OIDC), and the token that comes back is a Dozzle JWT. That keeps the
// MCP spec's requirements (dynamic registration, PKCE, audience-bound tokens)
// off the IdP, most of which support only some of them.
package oauth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/go-chi/jwtauth/v5"
)

const (
	// Scope is the one scope there is: read access through the MCP tools.
	Scope = "mcp"

	accessTokenTTL = time.Hour
	// refreshTokenTTL is absolute from the original consent, not sliding, so a
	// client is asked to be approved again at least this often. Under oidc the
	// roles in the token are the ones the IdP gave at that login.
	refreshTokenTTL = 30 * 24 * time.Hour
	codeTTL         = time.Minute

	tokenUseAccess  = "mcp_access"
	tokenUseRefresh = "mcp_refresh"
	tokenUseClient  = "mcp_client"
)

// Server is the authorization server. It is stateless apart from remembering which
// authorization codes were used, for the minute they live.
type Server struct {
	tokens auth.TokenAuthorizer
	// base is the router base, "" when Dozzle is mounted at /.
	base string
	// staticToken is --mcp-token, for headless clients such as an MCP gateway
	// that cannot sign in through a browser. Empty when unset.
	staticToken string

	mu sync.Mutex
	// used holds the codes exchanged here until they expire.
	used map[string]time.Time

	now func() time.Time
}

// pendingCode is what an authorization code carries. The client and redirect it
// was issued to are sealed in as additional data, see sealCode.
type pendingCode struct {
	// Session is the session JWT the user approved with. See issue.
	Session   string    `json:"s"`
	Challenge string    `json:"c"`
	Resource  string    `json:"r"`
	Expires   time.Time `json:"e"`
}

func New(tokens auth.TokenAuthorizer, base string) *Server {
	if base == "/" {
		base = ""
	}

	return &Server{
		tokens: tokens,
		base:   base,
		used:   make(map[string]time.Time),
		now:    time.Now,
	}
}

// clients signs client ids. Registration is stateless: the client id is a signed
// copy of what the client registered, so nothing is stored and there is nothing
// to fill up. Its key depends only on the session secret, so a users.yml edit
// does not orphan every registered client. On swarm nodes that secret can change
// while they run, so it is derived on every use.
func (s *Server) clients() *jwtauth.JWTAuth {
	return jwtauth.New("HS256", s.tokens.DerivedKey("mcp-oauth-clients"), nil)
}

// WithStaticToken makes the MCP endpoint also accept token as a Bearer token.
// A request carrying it runs with no user, so the tools see what the global
// filter allows.
func (s *Server) WithStaticToken(token string) *Server {
	s.staticToken = token
	return s
}

// codeCipher is derived on every use for the same reason as clients.
func (s *Server) codeCipher() (cipher.AEAD, error) {
	block, err := aes.NewCipher(s.tokens.DerivedKey("mcp-oauth-codes"))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func codeOwner(clientID, redirectURI string) []byte {
	return fmt.Appendf(nil, "%q %q", clientID, redirectURI)
}

// sealCode puts everything about the grant in the code itself, encrypted, because
// the swarm node that exchanges it may not be the one that issued it.
func (s *Server) sealCode(code pendingCode, clientID, redirectURI string) (string, error) {
	aead, err := s.codeCipher()
	if err != nil {
		return "", err
	}
	plain, err := json.Marshal(code)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(aead.Seal(nil, nil, plain, codeOwner(clientID, redirectURI))), nil
}

// takeCode is single use whether or not the exchange that follows succeeds.
// shortcut: single use per node, so a swarm could accept a code once on each
// within its minute. The PKCE verifier only the client has still guards that.
func (s *Server) takeCode(raw, clientID, redirectURI string) (pendingCode, bool) {
	aead, err := s.codeCipher()
	if err != nil {
		return pendingCode{}, false
	}
	sealed, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	if err != nil {
		return pendingCode{}, false
	}
	plain, err := aead.Open(nil, nil, sealed, codeOwner(clientID, redirectURI))
	if err != nil {
		return pendingCode{}, false
	}
	var code pendingCode
	now := s.now()
	if err := json.Unmarshal(plain, &code); err != nil || now.After(code.Expires) {
		return pendingCode{}, false
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.used, func(_ string, expires time.Time) bool { return now.After(expires) })
	if _, ok := s.used[string(sealed)]; ok {
		return pendingCode{}, false
	}
	s.used[string(sealed)] = code.Expires

	return code, true
}

func verifyPKCE(verifier, challenge string) bool {
	if verifier == "" {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))

	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge)) == 1
}

func randomString() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(buf), nil
}
