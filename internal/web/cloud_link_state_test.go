package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/amir20/dozzle/internal/notification"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type cloudLinkRecorder struct {
	HostService
	linked *notification.CloudConfig
}

func (s *cloudLinkRecorder) SetCloudConfig(cc *notification.CloudConfig) { s.linked = cc }

// The callback is a GET a cross-site page can navigate to with the session
// cookie attached, so it links only when it carries back the state this browser
// was given. In swarm mode another node may serve it.
func Test_cloudCallback_requires_state_from_same_browser(t *testing.T) {
	var exchanges atomic.Int32
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		w.Write([]byte(`{"key":"cloud-key","prefix":"clo"}`))
	}))
	defer cloud.Close()
	t.Setenv("DOLIGENCE_URL", cloud.URL)

	node1, node2 := restrictedHandler(t), restrictedHandler(t)
	node1.config.Base, node2.config.Base = "/dozzle", "/dozzle"
	rec := &cloudLinkRecorder{HostService: node2.hostService}
	node2.hostService = rec

	start := func() (string, *http.Cookie) {
		rr := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/dozzle/api/cloud/link", nil)
		r.Header.Set("X-Forwarded-Proto", "https")
		node1.startCloudLink(rr, r)
		require.Equal(t, http.StatusOK, rr.Code)
		var body struct{ State string }
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
		require.NotEmpty(t, body.State)
		cookies := rr.Result().Cookies()
		require.Len(t, cookies, 1)
		return body.State, cookies[0]
	}
	callback := func(query string, cookie *http.Cookie) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/dozzle/api/cloud/callback?"+query, nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		node2.cloudCallback(rr, r)
		return rr
	}

	state, cookie := start()
	assert.True(t, cookie.HttpOnly)
	assert.True(t, cookie.Secure)
	assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
	assert.Equal(t, "/dozzle", cookie.Path)

	// The drive-by from the advisory, then a state the attacker minted for
	// themselves, against a browser with no link and one with its own.
	attackerState, _ := start()
	for _, c := range []*http.Cookie{nil, cookie, {Name: cloudLinkCookieName, Value: ""}} {
		assert.Equal(t, http.StatusForbidden, callback("token=attacker", c).Code)
		assert.Equal(t, http.StatusForbidden, callback("token=attacker&state=", c).Code)
		assert.Equal(t, http.StatusForbidden, callback("token=attacker&state="+attackerState, c).Code)
	}
	assert.Nil(t, rec.linked)
	assert.Zero(t, exchanges.Load(), "a refused callback must not reach the cloud")

	rr := callback("token=good&state="+state, cookie)
	assert.Equal(t, http.StatusFound, rr.Code, "a link started on one node must finish on another")
	require.NotNil(t, rec.linked)
	assert.Equal(t, "cloud-key", rec.linked.APIKey)

	cleared := rr.Result().Cookies()
	require.Len(t, cleared, 1)
	assert.Equal(t, cloudLinkCookieName, cleared[0].Name)
	assert.Equal(t, cookie.Path, cleared[0].Path)
	assert.Negative(t, cleared[0].MaxAge)
}
