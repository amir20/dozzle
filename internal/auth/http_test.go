package auth

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsHTTPS(t *testing.T) {
	tests := []struct {
		name   string
		tls    bool
		header string
		want   bool
	}{
		{name: "direct tls", tls: true, want: true},
		{name: "plain http", want: false},
		{name: "single https", header: "https", want: true},
		{name: "single http", header: "http", want: false},
		{name: "uppercase https", header: "HTTPS", want: true},
		{name: "chained proxies https then http", header: "https, http", want: true},
		{name: "chained proxies without space", header: "https,https", want: true},
		{name: "chained proxies with leading whitespace", header: " https , http ", want: true},
		{name: "chained proxies http then https", header: "http, https", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://dozzle.example.com/", nil)
			if tt.tls {
				req.TLS = &tls.ConnectionState{}
			}
			if tt.header != "" {
				req.Header.Set("X-Forwarded-Proto", tt.header)
			}

			assert.Equal(t, tt.want, IsHTTPS(req))
		})
	}
}

func TestOriginAndCookieWithChainedProxies(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://internal:8080/api/auth/login", nil)
	req.Header.Set("X-Forwarded-Proto", "https, http")
	req.Header.Set("X-Forwarded-Host", "dozzle.example.com, proxy.internal")

	assert.Equal(t, "https://dozzle.example.com", Origin(req))

	w := httptest.NewRecorder()
	SetSessionCookie(w, req, "tok", 0)
	cookies := w.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.True(t, cookies[0].Secure)
}
