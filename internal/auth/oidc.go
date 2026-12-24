package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/go-chi/jwtauth/v5"
	"github.com/rs/zerolog/log"
)

// OIDCConfig is everything --auth-provider oidc needs. Unlike simple auth with
// OIDC bolted on, there is no users.yml behind it: the token is the user
// database, so the config also says where in the token roles and filters live.
type OIDCConfig struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	// DisplayName is the label on the login button.
	DisplayName string
	// RolesClaim and FiltersClaim are dot-separated paths that replace the
	// default search with the one path given. Empty means search the defaults.
	RolesClaim   string
	FiltersClaim string
	// Scopes are requested on top of openid, profile and email, separated by
	// commas or spaces.
	Scopes string
	// LogoutURL is --auth-logout-url. Unset, logout uses the issuer's own
	// end_session_endpoint from discovery.
	LogoutURL string
	// DataDir is where each session's ID token is kept for logout.
	DataDir string
	// IDTokenCookie also keeps it in a cookie when it fits, for swarm nodes, which
	// don't share DataDir.
	IDTokenCookie bool
}

// oidcAuthContext is the oidc provider: the IdP proves who you are and also
// says what you may do. Nothing about a user is read from disk.
type oidcAuthContext struct {
	*oauthFlow
	provider  *oidcProvider
	tokenAuth *jwtauth.JWTAuth
	ttl       time.Duration
	secret    []byte

	rolesClaims   []claimPath
	filtersClaims []claimPath

	idTokens  idTokenStore
	logoutURL string
}

// ErrPasswordLoginUnavailable is what CreateToken returns under the oidc
// provider. The route is not registered there, so it is only reachable from
// code, but the Authorizer interface still has to answer.
var ErrPasswordLoginUnavailable = errors.New("password login is not available with the oidc auth provider")

// NewOIDCAuth builds the oidc provider. base is the router base, secret is the
// persisted key from SessionSecret.
func NewOIDCAuth(config OIDCConfig, base string, ttl time.Duration, secret []byte) *oidcAuthContext {
	provider := NewOIDCProvider(config.Issuer, config.ClientID, config.ClientSecret, config.DisplayName).AddScopes(config.Scopes)
	// sub is the key here and the email is only for display, so an issuer that
	// grants no email scope, or one that never marks addresses verified, is fine.
	provider.requireVerifiedEmail = false

	// The issuer and client id are hashed in with the secret so that repointing
	// Dozzle at a different IdP invalidates every session minted under the old
	// one: the same sub at a different issuer is a different person.
	h := sha256.New()
	h.Write(secret)
	h.Write([]byte(provider.issuer))
	h.Write([]byte(config.ClientID))

	a := &oidcAuthContext{
		provider:      provider,
		tokenAuth:     jwtauth.New("HS256", h.Sum(nil), nil),
		ttl:           ttl,
		secret:        secret,
		rolesClaims:   claimSearch(config.RolesClaim, "roles", config.ClientID),
		filtersClaims: claimSearch(config.FiltersClaim, "filters", config.ClientID),
		idTokens:      newIDTokenStore(config.DataDir, ttl),
		logoutURL:     strings.TrimSpace(config.LogoutURL),
	}
	a.oauthFlow = newOAuthFlow(base, ttl, a.loginUser, provider)
	a.idTokenCookie = config.IDTokenCookie

	return a
}

// claimSearch is the list of paths tried for a claim, in order. An explicit
// path replaces the search outright.
//
// groups is deliberately absent from the defaults. At Authentik or Google every
// user has one, so including it would turn "denied" into "signed in and can
// read every container".
func claimSearch(explicit, name, clientID string) []claimPath {
	if path := parseClaimPath(explicit); len(path) > 0 {
		return []claimPath{path}
	}

	return []claimPath{
		{"dozzle_" + name},
		{"resource_access", clientID, name},
		{name},
	}
}

// RolesClaims describes the paths roles are read from, for the startup log.
func (a *oidcAuthContext) RolesClaims() string {
	return describePaths(a.rolesClaims)
}

func describePaths(paths []claimPath) string {
	names := make([]string, 0, len(paths))
	for _, path := range paths {
		names = append(names, path.String())
	}

	return strings.Join(names, ", ")
}

// PasswordLoginEnabled is always false: there is no password to check against.
func (a *oidcAuthContext) PasswordLoginEnabled() bool { return false }

func (a *oidcAuthContext) CreateToken(username, password string) (string, error) {
	return "", ErrPasswordLoginUnavailable
}

// loginUser is where the token becomes a user. A token with no roles claim, or
// an empty one, is refused: the IdP has not said this person may use Dozzle.
// A claim that is present but names no Dozzle role signs in with no
// privileges, the same as roles: none in users.yml.
func (a *oidcAuthContext) loginUser(provider IdentityProvider, identity externalIdentity) (string, bool) {
	if identity.Sub == "" {
		log.Warn().Msg("OIDC login rejected: the issuer returned no sub claim")
		return "", false
	}

	roles, rolesPath, ok := identity.Claims.strings(a.rolesClaims)
	if !ok || len(roles) == 0 {
		log.Warn().
			Str("sub", identity.Sub).
			Str("login", identity.Login).
			Str("tried", describePaths(a.rolesClaims)).
			Msg("OIDC login rejected: no roles claim found in the ID token or userinfo, or it was empty")
		return "", false
	}

	if path, bad := identity.Claims.unusable(a.filtersClaims); bad {
		log.Warn().Str("sub", identity.Sub).Str("claim", path.String()).Msg("OIDC login rejected: the filters claim does not hold strings")
		return "", false
	}

	var filters []string
	if values, path, ok := identity.Claims.strings(a.filtersClaims); ok {
		filters = values
		log.Debug().Str("claim", path.String()).Strs("filters", filters).Msg("Resolved OIDC filters claim")
	}

	rolesRaw := strings.Join(roles, ",")
	filtersRaw := strings.Join(filters, ",")

	// Validated here so a typo in the IdP fails the login loudly rather than
	// every request quietly.
	if _, err := container.ParseContainerFilter(filtersRaw); err != nil {
		log.Warn().Err(err).Str("sub", identity.Sub).Str("filters", filtersRaw).Msg("OIDC login rejected: the filters claim is not a valid container filter")
		return "", false
	}

	picture := sessionPicture(identity.Picture)
	user := a.newUser(identity.Sub, identity.Login, identity.Email, identity.Name, picture, rolesRaw, filtersRaw)

	session, err := newSessionID()
	if err != nil {
		log.Error().Err(err).Msg("Could not create a session id after OIDC login")
		return "", false
	}

	// Roles and filters ride in the session as the raw claim strings and are
	// parsed again on every request. There is no users.yml to re-read, so the
	// session is the only copy; a change at the IdP lands at the next login.
	claims := map[string]any{
		"sub":      identity.Sub,
		"username": identity.Login,
		"email":    identity.Email,
		"name":     identity.Name,
		"picture":  picture,
		"roles":    rolesRaw,
		"filters":  filtersRaw,
		// session names the file the raw ID token is kept in for logout. The
		// token itself can be far larger than a cookie holds.
		"session": session,
	}
	jwtauth.SetIssuedNow(claims)
	if a.ttl > 0 {
		jwtauth.SetExpiryIn(claims, a.ttl)
	}

	_, token, err := a.tokenAuth.Encode(claims)
	if err != nil {
		log.Error().Err(err).Msg("Could not create token after OIDC login")
		return "", false
	}

	// Browsers drop a cookie past ~4KB without telling anyone, so the user just
	// lands back on the login page. Refuse here instead, where it can be logged.
	if len(token) > maxSessionCookieBytes {
		log.Warn().
			Str("sub", identity.Sub).
			Int("bytes", len(token)).
			Msg("OIDC login rejected: the session token is too large for a browser cookie, check for oversized name, email, roles or filters claims")
		return "", false
	}

	if identity.IDToken != "" {
		a.idTokens.prune(user.Username)
		if err := a.idTokens.save(user.Username, session, identity.IDToken); err != nil {
			log.Warn().Err(err).Str("user", user.Username).Msg("Could not store the ID token; the issuer will ask to confirm logout")
		}
	}

	log.Info().
		Str("user", user.Username).
		Str("login", identity.Login).
		Str("claim", rolesPath.String()).
		Strs("roles", roles).
		Msg("Token created")

	return token, true
}

// maxSessionCookieBytes leaves room under the browser's 4096 byte cookie limit
// for the name and attributes.
const maxSessionCookieBytes = 3900

// maxPictureBytes caps the picture carried in the session. Some issuers send a
// data: URL of the image itself, several KB, which would overflow the cookie.
const maxPictureBytes = 1024

// sessionPicture keeps only a picture the avatar handler would actually fetch,
// so a data: URL or an oversized link never reaches the session cookie.
func sessionPicture(picture string) string {
	picture = User{Picture: picture}.PictureURL()
	if len(picture) > maxPictureBytes {
		return ""
	}

	return picture
}

// newUser builds the request-scoped user from what the session carries.
//
// sub keys the user, and with it the profile directory, because it is the one
// claim the spec guarantees stable and unique. preferred_username is not: an
// IdP may let it change or be reused. The display name falls back through
// preferred_username and email so the menu never shows a bare UUID unless the
// issuer gave nothing else.
func (a *oidcAuthContext) newUser(sub, login, email, name, picture, rolesRaw, filtersRaw string) User {
	if name == "" {
		name = login
	}
	if name == "" {
		name = email
	}
	if name == "" {
		name = sub
	}

	labels, _ := container.ParseContainerFilter(filtersRaw)

	user := newUser(profileKey(sub), email, name, labels, ParseRole(rolesRaw))
	user.Picture = picture

	return user
}

// profileKey is the directory name under /data for a subject. sub is opaque
// and some issuers put a slash in it, which the profile store rightly refuses
// as a path, so such a value is hashed instead of written as is.
func profileKey(sub string) string {
	if filepath.Base(sub) == sub && sub != "." && sub != ".." {
		return sub
	}

	sum := sha256.Sum256([]byte(sub))

	return "oidc-" + hex.EncodeToString(sum[:8])
}

func (a *oidcAuthContext) AuthMiddleware(next http.Handler) http.Handler {
	return jwtauth.Verifier(a.tokenAuth)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user := a.userFromToken(r.Context()); user != nil {
			r = r.WithContext(WithUser(r.Context(), *user))
		}

		next.ServeHTTP(w, r)
	}))
}

// userFromToken rebuilds the user from the verified session. It returns nil for
// a missing or invalid token, or one that is not a session, so the request falls
// through to RequireAuthentication as unauthenticated.
func (a *oidcAuthContext) userFromToken(ctx context.Context) *User {
	_, claims, err := jwtauth.FromContext(ctx)
	if err != nil || !isSessionClaims(claims) {
		return nil
	}

	return a.UserFromClaims(claims)
}

func (a *oidcAuthContext) UserFromClaims(claims map[string]any) *User {
	str := func(key string) string {
		s, _ := claims[key].(string)
		return s
	}

	sub := str("sub")
	if sub == "" {
		return nil
	}
	// Checked at login, but a session can outlive an upgrade that reads filters more
	// strictly, and no filter means every container.
	if _, err := container.ParseContainerFilter(str("filters")); err != nil {
		log.Warn().Err(err).Str("sub", sub).Msg("OIDC session rejected: its filter is not valid, sign in again")
		return nil
	}

	user := a.newUser(sub, str("username"), str("email"), str("name"), str("picture"), str("roles"), str("filters"))

	return &user
}

func (a *oidcAuthContext) SignToken(claims map[string]any) (string, error) {
	_, token, err := a.tokenAuth.Encode(claims)
	return token, err
}

func (a *oidcAuthContext) VerifyToken(token string) (map[string]any, error) {
	return verifyClaims(a.tokenAuth, token)
}

func (a *oidcAuthContext) DerivedKey(purpose string) []byte {
	return deriveKey(a.secret, purpose)
}
