package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/go-chi/jwtauth/v5"
	"github.com/rs/zerolog/log"
)

type simpleAuthContext struct {
	UserDatabase UserDatabase
	// tokenAuth is derived from the users as read at keyedAt. Read it through
	// signer, which derives it again once users.yml has been reloaded.
	tokenAuth *jwtauth.JWTAuth
	keyedAt   time.Time
	ttl       time.Duration
	secret    []byte
	// secretFrom is set by DeriveSecret.
	secretFrom func(users map[string]*User) []byte
	// UserDatabase.Find reloads users.yml in place, and the middleware now calls it
	// on every request, so the reload has to be serialized.
	mu sync.Mutex
}

var ErrInvalidCredentials = errors.New("invalid credentials")

// NewSimpleAuth builds the simple auth context. secret is the persisted random
// key from SessionSecret; it is what the signing key's entropy comes from.
func NewSimpleAuth(userDatabase UserDatabase, ttl time.Duration, secret []byte) *simpleAuthContext {
	return &simpleAuthContext{
		UserDatabase: userDatabase,
		tokenAuth:    deriveTokenAuth(userDatabase, secret),
		keyedAt:      userDatabase.LastRead,
		ttl:          ttl,
		secret:       secret,
	}
}

// DeriveSecret takes the secret from the users, now and after every reload. Swarm
// nodes need that: one that restarts after an edit to users.yml would otherwise
// sign differently from those that only reloaded it.
func (a *simpleAuthContext) DeriveSecret(from func(users map[string]*User) []byte) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.secretFrom = from
	a.rekey()
}

// rekey runs with mu held.
func (a *simpleAuthContext) rekey() {
	if a.secretFrom != nil {
		a.secret = a.secretFrom(a.UserDatabase.Users)
	}
	a.tokenAuth = deriveTokenAuth(a.UserDatabase, a.secret)
	a.keyedAt = a.UserDatabase.LastRead
}

func deriveTokenAuth(userDatabase UserDatabase, secret []byte) *jwtauth.JWTAuth {
	// The users are hashed on top of the secret rather than instead of it. On
	// their own they are not secret at all: an OAuth-only account has no password
	// hash, leaving a digest over a role name, an email and a GitHub login that
	// anyone who can guess them can reproduce and sign tokens with.
	//
	// Hash the users in a stable order. Ranging over the map directly makes the
	// digest depend on Go's randomized map iteration order, so any users.yml with
	// more than one user derives a different signing key on every start and
	// silently invalidates every session on restart.
	//
	// The linked OAuth accounts are part of the digest for the same reason the
	// password is: repointing a user at a different GitHub login has to rotate
	// sessions, or the sessions minted under the old link outlive it.
	h := sha256.New()
	h.Write(secret)
	for _, username := range slices.Sorted(maps.Keys(userDatabase.Users)) {
		user := userDatabase.Users[username]
		h.Write([]byte(user.Password))
		h.Write([]byte(user.RolesConfigured))
		h.Write([]byte(user.Email))
		h.Write([]byte(user.Github))
	}

	return jwtauth.New("HS256", h.Sum(nil), nil)
}

// signer returns the key for users.yml as it is on disk now, so changing a
// password or a linked account ends the sessions minted before the edit.
//
// Whoever checks a credential and then signs a session for it takes the signer
// before the check and signs with that one. Taking it after would let an edit
// that lands in between turn the old credential into a session on the new key.
func (a *simpleAuthContext) signer() *jwtauth.JWTAuth {
	a.mu.Lock()
	defer a.mu.Unlock()

	// A failed read keeps the old key. Nobody gets in on it: find reads the same
	// file, logs the error and resolves to no user.
	_ = a.UserDatabase.readFileIfChanged()

	// find can be the one that reloaded, so compare read times.
	if !a.UserDatabase.LastRead.Equal(a.keyedAt) {
		a.rekey()
	}

	return a.tokenAuth
}

// find returns the user by value. UserDatabase.Find hands back a pointer into
// UserDatabase.Users and reloads users.yml as it goes, so dereferencing it under
// the lock keeps a reload from racing whoever is reading the user.
func (a *simpleAuthContext) find(username string) (User, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	user := a.UserDatabase.Find(username)
	if user == nil {
		return User{}, false
	}

	return *user, true
}

// PasswordLoginEnabled reports whether the password form can succeed for anyone.
// When it cannot, the login page drops the username and password fields instead
// of offering a form with no possible answer.
func (a *simpleAuthContext) PasswordLoginEnabled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.UserDatabase.AnyPassword()
}

// findByGithub resolves a GitHub login to a user, by value and under the same
// lock as find, so the users.yml reload cannot race the read.
func (a *simpleAuthContext) findByGithub(login string) (User, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	user := a.UserDatabase.FindByGithub(login)
	if user == nil {
		return User{}, false
	}

	return *user, true
}

// findByEmail is findByGithub for a verified email address.
func (a *simpleAuthContext) findByEmail(email string) (User, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	user := a.UserDatabase.FindByEmail(email)
	if user == nil {
		return User{}, false
	}

	return *user, true
}

// dummyPasswordHash is a bcrypt hash at the cost Dozzle hashes passwords with
// (BcryptCost). It is only ever compared against, so a login for a missing
// user costs as much as a real one.
const dummyPasswordHash = "$2a$11$KYMFjH5/kiNkxNwfqKnp6u/HiKd9VUfdklRWK2d0LleFkJVId0B8S"

func (a *simpleAuthContext) CreateToken(username, password string) (string, error) {
	signer := a.signer()
	user, ok := a.find(username)
	// An account linked only to an OAuth provider carries no hash to compare,
	// and CompareHashAndPassword would log a bogus "invalid hash length" for
	// every attempt against one. Both cases still pay for a bcrypt compare, so
	// response time doesn't tell which usernames exist.
	if !ok || user.Password == "" {
		CompareHashAndPassword(dummyPasswordHash, password)
		return "", ErrInvalidCredentials
	}
	if !CompareHashAndPassword(user.Password, password) {
		return "", ErrInvalidCredentials
	}

	return a.issueToken(signer, user)
}

// issueToken mints the session JWT. Password login and the OAuth callback both
// land here, so a session is indistinguishable however the user proved who they
// are, and everything downstream of the token stays untouched.
func (a *simpleAuthContext) issueToken(signer *jwtauth.JWTAuth, user User) (string, error) {
	// Identity only. Everything else about the user is read from users.yml per
	// request, so anything baked in here would just be a copy that goes stale.
	claims := map[string]any{"username": user.Username}
	jwtauth.SetIssuedNow(claims)

	if a.ttl > 0 {
		jwtauth.SetExpiryIn(claims, a.ttl)
	}

	_, tokenString, err := signer.Encode(claims)
	if err != nil {
		return "", err
	}

	return tokenString, nil
}

// TTL is the configured session lifetime, exposed so the OAuth callback can set
// the same cookie expiry the password path does.
func (a *simpleAuthContext) TTL() time.Duration {
	return a.ttl
}

func (a *simpleAuthContext) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signer := a.signer()
		token, err := jwtauth.VerifyRequest(signer, r, jwtauth.TokenFromHeader, jwtauth.TokenFromCookie)
		r = r.WithContext(jwtauth.NewContext(r.Context(), token, err))

		// The roles claim is a bitmask frozen at login, so it goes stale the moment
		// the set of roles grows: a session minted before the cloud role existed
		// carries a mask without that bit and quietly loses the feature until the
		// user happens to log out. The same is true of a roles or filter edit in
		// users.yml. Resolve both from the database per request and let the token
		// prove only who the user is.
		if user := a.userFromToken(r.Context()); user != nil {
			a.slideSession(w, r, signer, *user)
			r = r.WithContext(WithUser(r.Context(), *user))
		}

		next.ServeHTTP(w, r)
	})
}

// slideSession re-issues the session once it is more than halfway through its
// life, so an instance in regular use never reaches the TTL at all.
//
// Without it the token minted at login is the only one there ever is: with
// --auth-ttl=12h a phone parked on the log view is signed out twelve hours
// after the password was typed, however much it was used in between, and
// nothing renews it short of visiting the login page.
//
// Half is what keeps the write rare. Re-signing on every request would put a
// Set-Cookie on every SSE response and every poll for no gain, while half a TTL
// is already a longer gap between visits than a session worth keeping alive
// would ever have.
func (a *simpleAuthContext) slideSession(w http.ResponseWriter, r *http.Request, signer *jwtauth.JWTAuth, user User) {
	// ttl 0 is --auth-ttl=session: no exp claim to move, and the cookie already
	// lives exactly as long as the browser says it does.
	if a.ttl <= 0 {
		return
	}

	token, _, err := jwtauth.FromContext(r.Context())
	if err != nil || token == nil {
		return
	}

	expiry, ok := token.Expiration()
	if !ok || time.Until(expiry) > a.ttl/2 {
		return
	}

	fresh, err := a.issueToken(signer, user)
	if err != nil {
		// The session the caller already holds is still valid, so this is not
		// worth failing the request over; it just expires on the old schedule.
		log.Warn().Err(err).Str("user", user.Username).Msg("Could not renew the session token")
		return
	}

	SetSessionCookie(w, r, fresh, a.ttl)
}

// userFromToken resolves the verified session against users.yml. It returns nil
// for a missing or invalid token, for a token that is not a session, and for a
// user who is no longer configured, so the request falls through to
// RequireAuthentication as unauthenticated.
func (a *simpleAuthContext) userFromToken(ctx context.Context) *User {
	_, claims, err := jwtauth.FromContext(ctx)
	if err != nil || !isSessionClaims(claims) {
		return nil
	}

	return a.UserFromClaims(claims)
}

func (a *simpleAuthContext) UserFromClaims(claims map[string]any) *User {
	username, ok := claims["username"].(string)
	if !ok || username == "" {
		return nil
	}

	user, ok := a.find(username)
	if !ok {
		log.Debug().Str("username", username).Msg("Token is valid but user is no longer in the user database")
		return nil
	}

	user.Password = ""

	return &user
}

func (a *simpleAuthContext) SignToken(claims map[string]any) (string, error) {
	_, token, err := a.signer().Encode(claims)
	return token, err
}

func (a *simpleAuthContext) VerifyToken(token string) (map[string]any, error) {
	return verifyClaims(a.signer(), token)
}

func (a *simpleAuthContext) DerivedKey(purpose string) []byte {
	a.signer() // picks up an edit to users.yml, which can change the secret

	a.mu.Lock()
	defer a.mu.Unlock()

	return deriveKey(a.secret, purpose)
}
