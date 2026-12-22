package web

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"time"

	"github.com/amir20/dozzle/internal/auth"
)

const (
	cloudLinkCookieName = "dozzle_cloud_link"
	cloudLinkStateTTL   = 10 * time.Minute
)

// setCloudLinkCookie holds the state that ties a cloud callback to a link the
// same browser started. The callback is a GET that a cross-site page can
// navigate to with the session cookie attached, so the session alone does not
// prove the person meant to link. A cross-site page can neither read nor set
// this cookie; same-site pages are trusted, as with the OAuth state cookie. It
// lives in the browser because in swarm mode the callback can reach a different
// node from the one that started the link.
func (h *handler) setCloudLinkCookie(w http.ResponseWriter, r *http.Request, state string, maxAge int) {
	path := h.config.Base
	if path == "" {
		path = "/"
	}
	http.SetCookie(w, &http.Cookie{
		Name:     cloudLinkCookieName,
		Value:    state,
		HttpOnly: true,
		Path:     path,
		// Coming back from Dozzle Cloud is a cross-site top-level navigation:
		// Lax sends the cookie on that, Strict would not.
		SameSite: http.SameSiteLaxMode,
		Secure:   auth.IsHTTPS(r),
		MaxAge:   maxAge,
	})
}

// consumeCloudLinkState reports whether the callback carries the state this
// browser was given. The cookie is cleared on first use, valid or not.
func (h *handler) consumeCloudLinkState(w http.ResponseWriter, r *http.Request) bool {
	cookie, err := r.Cookie(cloudLinkCookieName)
	if err != nil {
		return false
	}
	h.setCloudLinkCookie(w, r, "", -1)
	return cookie.Value != "" &&
		subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(r.URL.Query().Get("state"))) == 1
}

func (h *handler) startCloudLink(w http.ResponseWriter, r *http.Request) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start cloud link")
		return
	}
	state := base64.RawURLEncoding.EncodeToString(b)
	h.setCloudLinkCookie(w, r, state, int(cloudLinkStateTTL.Seconds()))
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"state": state})
}
