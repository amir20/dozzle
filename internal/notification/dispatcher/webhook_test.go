package dispatcher

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/amir20/dozzle/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestNotification(detail string) types.Notification {
	return types.Notification{
		ID:     "test-123",
		Type:   types.LogNotification,
		Detail: detail,
		Container: types.NotificationContainer{
			ID:       "abc123",
			Name:     "my-container",
			Image:    "nginx:latest",
			HostName: "docker-host",
		},
		Log: &types.NotificationLog{
			Message:   detail,
			Level:     "info",
			Stream:    "stdout",
			Timestamp: time.Now().Unix(),
		},
		Timestamp: time.Now(),
	}
}

func TestExecuteJSONTemplate_EscapesQuotes(t *testing.T) {
	templateText := `{"message": "{{ .Detail }}"}`
	notification := newTestNotification(`Server started {"service":"scoutarr","port":5839}`)

	payload, err := executeJSONTemplate(templateText, notification)
	require.NoError(t, err)

	var result map[string]any
	err = json.Unmarshal(payload, &result)
	require.NoError(t, err, "output should be valid JSON, got: %s", string(payload))
	assert.Equal(t, `Server started {"service":"scoutarr","port":5839}`, result["message"])
}

func TestExecuteJSONTemplate_EscapesNewlines(t *testing.T) {
	templateText := `{"message": "{{ .Detail }}"}`
	notification := newTestNotification("line1\nline2\nline3")

	payload, err := executeJSONTemplate(templateText, notification)
	require.NoError(t, err)

	var result map[string]any
	err = json.Unmarshal(payload, &result)
	require.NoError(t, err, "output should be valid JSON, got: %s", string(payload))
	assert.Equal(t, "line1\nline2\nline3", result["message"])
}

func TestExecuteJSONTemplate_EscapesBackslashes(t *testing.T) {
	templateText := `{"message": "{{ .Detail }}"}`
	notification := newTestNotification(`path\to\file`)

	payload, err := executeJSONTemplate(templateText, notification)
	require.NoError(t, err)

	var result map[string]any
	err = json.Unmarshal(payload, &result)
	require.NoError(t, err, "output should be valid JSON, got: %s", string(payload))
	assert.Equal(t, `path\to\file`, result["message"])
}

func TestExecuteJSONTemplate_MultiplePlaceholders(t *testing.T) {
	templateText := `{"title": "{{ .Container.Name }}", "description": "{{ .Detail }}"}`
	notification := newTestNotification(`error: "something" broke`)

	payload, err := executeJSONTemplate(templateText, notification)
	require.NoError(t, err)

	var result map[string]any
	err = json.Unmarshal(payload, &result)
	require.NoError(t, err, "output should be valid JSON, got: %s", string(payload))
	assert.Equal(t, "my-container", result["title"])
	assert.Equal(t, `error: "something" broke`, result["description"])
}

func TestExecuteJSONTemplate_NestedObjects(t *testing.T) {
	templateText := `{
		"embeds": [
			{
				"title": "{{ .Container.Name }}",
				"description": "{{ .Detail }}",
				"fields": [
					{"name": "Host", "value": "{{ .Container.HostName }}"}
				]
			}
		]
	}`
	notification := newTestNotification(`log with "quotes" and {braces}`)

	payload, err := executeJSONTemplate(templateText, notification)
	require.NoError(t, err)

	var result map[string]any
	err = json.Unmarshal(payload, &result)
	require.NoError(t, err, "output should be valid JSON, got: %s", string(payload))

	embeds := result["embeds"].([]any)
	embed := embeds[0].(map[string]any)
	assert.Equal(t, "my-container", embed["title"])
	assert.Equal(t, `log with "quotes" and {braces}`, embed["description"])

	fields := embed["fields"].([]any)
	field := fields[0].(map[string]any)
	assert.Equal(t, "docker-host", field["value"])
}

func TestExecuteJSONTemplate_StaticStringsUnchanged(t *testing.T) {
	templateText := `{"type": "section", "text": "{{ .Detail }}"}`
	notification := newTestNotification("hello")

	payload, err := executeJSONTemplate(templateText, notification)
	require.NoError(t, err)

	var result map[string]any
	err = json.Unmarshal(payload, &result)
	require.NoError(t, err)
	assert.Equal(t, "section", result["type"])
	assert.Equal(t, "hello", result["text"])
}

func TestExecuteJSONTemplate_ConcatenatedPlaceholders(t *testing.T) {
	templateText := `{"text": "{{ .Container.Name }}: {{ .Detail }}"}`
	notification := newTestNotification(`"critical" failure`)

	payload, err := executeJSONTemplate(templateText, notification)
	require.NoError(t, err)

	var result map[string]any
	err = json.Unmarshal(payload, &result)
	require.NoError(t, err, "output should be valid JSON, got: %s", string(payload))
	assert.Equal(t, `my-container: "critical" failure`, result["text"])
}

func TestExecuteJSONTemplate_InvalidJSONFallsBackToTextTemplate(t *testing.T) {
	// Not valid JSON, but valid Go template — should fall back to raw execution
	templateText := `{{ .Container.Name }}: {{ .Detail }}`
	notification := newTestNotification("some log")

	payload, err := executeJSONTemplate(templateText, notification)
	require.NoError(t, err)
	assert.Equal(t, "my-container: some log", string(payload))
}

func TestNewWebhookDispatcher_RejectsNonHTTPSchemes(t *testing.T) {
	cases := []string{
		"file:///etc/passwd",
		"gopher://example.com/",
		"ftp://example.com/",
		"javascript:alert(1)",
	}
	for _, raw := range cases {
		_, err := NewWebhookDispatcher("t", raw, "", nil)
		assert.Error(t, err, "scheme %q should be rejected", raw)
	}
}

func TestNewWebhookDispatcher_AcceptsHTTPAndHTTPS(t *testing.T) {
	for _, raw := range []string{"http://example.com/hook", "https://example.com/hook", "HTTP://example.com/hook"} {
		_, err := NewWebhookDispatcher("t", raw, "", nil)
		assert.NoError(t, err, "scheme in %q should be allowed", raw)
	}
}

func TestSendTest_RejectsLoopbackTarget(t *testing.T) {
	w, err := NewWebhookDispatcher("t", "http://127.0.0.1:1/hook", "", nil)
	require.NoError(t, err)

	result := w.SendTest(context.Background(), newTestNotification("x"))
	assert.False(t, result.Success)
	assert.Contains(t, result.Error, "blocked address range")
}

func TestSendTest_RejectsLinkLocalTarget(t *testing.T) {
	w, err := NewWebhookDispatcher("t", "http://169.254.169.254/latest/meta-data/", "", nil)
	require.NoError(t, err)

	result := w.SendTest(context.Background(), newTestNotification("x"))
	assert.False(t, result.Success)
	assert.Contains(t, result.Error, "blocked address range")
}

// TestSendTest_DoesNotReflectResponseBody confirms that an attacker controlling
// a webhook target that returns non-2xx with sensitive body content cannot
// recover that body through the TestResult.Error field.
func TestSendTest_DoesNotReflectResponseBody(t *testing.T) {
	const secret = "SUPER_SECRET_TOKEN_abcdef123"
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.WriteHeader(http.StatusUnauthorized)
		rw.Write([]byte(secret))
	}))
	defer srv.Close()

	w, err := NewWebhookDispatcher("t", srv.URL, "", nil)
	require.NoError(t, err)
	// Allow loopback for this test only by swapping in a default transport.
	w.client = &http.Client{Timeout: 5 * time.Second}

	result := w.SendTest(context.Background(), newTestNotification("x"))
	assert.False(t, result.Success)
	require.NotNil(t, result.StatusCode)
	assert.Equal(t, http.StatusUnauthorized, result.StatusCode)
	assert.NotContains(t, result.Error, secret, "response body must not leak into Error")
}

func TestIsBlockedIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"::1",
		"169.254.169.254",
		"fe80::1",
		"224.0.0.1",
		"0.0.0.0",
		"0.1.2.3",         // 0.0.0.0/8 — routes to localhost on Linux
		"0.255.255.255",   // top of 0.0.0.0/8
		"255.255.255.255", // limited broadcast

		// IPv6 transition addresses embedding a blocked IPv4
		"2002:7f00:0001::1",                       // 6to4 -> 127.0.0.1
		"2002:a9fe:a9fe::1",                       // 6to4 -> 169.254.169.254
		"2002:0000:0001::1",                       // 6to4 -> 0.0.0.1
		"64:ff9b::7f00:1",                         // NAT64 WKP -> 127.0.0.1
		"64:ff9b::a9fe:a9fe",                      // NAT64 WKP -> 169.254.169.254
		"64:ff9b:1::7f00:1",                       // NAT64 local-use prefix
		"64:ff9b:0:7f00:1::",                      // NAT64 WKP at /48 -> 127.0.0.1
		"64:ff9b:0:a9fe:a9fe::",                   // NAT64 WKP at /48 -> 169.254.169.254
		"2001:0000:dead:beef:0000:0000:80ff:fffe", // Teredo -> client 127.0.0.1
		"2001:0000:7f00:0001::1",                  // Teredo -> server 127.0.0.1
		"::7f00:1",                                // IPv4-compatible -> 127.0.0.1
		"::a9fe:a9fe",                             // IPv4-compatible -> 169.254.169.254
		"::ffff:0:7f00:1",                         // IPv4-translated -> 127.0.0.1
		"::ffff:0:a9fe:a9fe",                      // IPv4-translated -> 169.254.169.254
		"2001:db8::5efe:7f00:1",                   // ISATAP -> 127.0.0.1
		"2001:db8::200:5efe:a9fe:a9fe",            // ISATAP (global u-bit) -> 169.254.169.254
	}
	for _, s := range blocked {
		ip := net.ParseIP(s)
		require.NotNil(t, ip, s)
		assert.True(t, isBlockedIP(ip), "%s should be blocked", s)
	}

	allowed := []string{
		"192.168.1.50",
		"10.0.0.5",
		"172.16.5.10",
		"8.8.8.8",
		"2606:4700:4700::1111",
		"2002:0808:0808::1",       // 6to4 -> 8.8.8.8
		"64:ff9b::808:808",        // NAT64 WKP -> 8.8.8.8
		"2001:0:808:808::1",       // Teredo with public server/client
		"::ffff:0:808:808",        // IPv4-translated -> 8.8.8.8
		"2a00:1450::5efe:808:808", // ISATAP -> 8.8.8.8
	}
	for _, s := range allowed {
		ip := net.ParseIP(s)
		require.NotNil(t, ip, s)
		assert.False(t, isBlockedIP(ip), "%s should be allowed", s)
	}
}

// guard against accidental reintroduction of the body in the Error field
func TestSendTest_ErrorOmitsResponseBodySubstring(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.WriteHeader(http.StatusInternalServerError)
		rw.Write([]byte("internal-marker-9f7c"))
	}))
	defer srv.Close()

	w, err := NewWebhookDispatcher("t", srv.URL, "", nil)
	require.NoError(t, err)
	w.client = &http.Client{Timeout: 5 * time.Second}

	result := w.SendTest(context.Background(), newTestNotification("x"))
	assert.False(t, strings.Contains(result.Error, "internal-marker"))
}

func TestExecuteJSONTemplate_StopsRunawayTemplates(t *testing.T) {
	double := strings.Repeat(`{{$x = printf "%s%s" $x $x}}`, 60)
	for name, tmpl := range map[string]string{
		"output":         `{{range 100000000000}}aaaaaaaaaaaaaaaa{{end}}`,
		"json output":    `{"text":"{{range 100000000000}}aaaaaaaaaaaaaaaa{{end}}"}`,
		"silent loop":    `{{range 100000000000}}{{end}}`,
		"nested loop":    `{{if true}}{{range 100000000000}}{{end}}{{end}}`,
		"recursion":      `{{define "a"}}{{template "a"}}{{template "a"}}{{end}}{{template "a"}}`,
		"doubled value":  `{{$x := "aaaaaaaa"}}` + double,
		"padded value":   `{{$x := printf "%[1]1000000d%[1]1000000d%[1]1000000d%[1]1000000d%[1]1000000d%[1]1000000d%[1]1000000d%[1]1000000d%[1]1000000d" 1}}`,
		"padded in loop": `{{$y := ""}}{{range 99999}}{{$y = printf "%1000000d" 1}}{{$y = printf "%1000000d" 1}}{{end}}`,
		"slow compares": `{{$x := printf "%8000000d" 1}}{{$y := printf "%8000000d" 2}}{{range 99999}}` +
			strings.Repeat(`{{if eq $x $y}}{{end}}`, 40_000) + `{{end}}`,
		"kept values":    strings.Repeat(`{{$y := printf "%1000000d" 1}}`, 2000),
		"escaped loop":   `{{$x := printf "%1000000d" 1}}{{range 99999}}{{$y := html $x}}{{end}}`,
		"width argument": `{{printf "%*d" 1000000 1}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := executeJSONTemplate(tmpl, map[string]any{})
			require.Error(t, err)
		})
	}
}

// The deadline is only checked between actions, so the source cap is what bounds one.
func TestTemplateSourceIsCapped(t *testing.T) {
	head := `{{$x := printf "%8000000d" 1}}{{$y := printf "%8000000d" 2}}{{print`
	compare := ` (eq $x $y)`
	largest := head + strings.Repeat(compare, (maxTemplateSource-len(head)-2)/len(compare)) + `}}`

	start := time.Now()
	executeJSONTemplate(largest, map[string]any{})
	assert.Less(t, time.Since(start), 15*time.Second)

	_, err := NewWebhookDispatcher("test", "https://example.com", largest+strings.Repeat(" ", 100), nil)
	require.ErrorContains(t, err, "larger than 64 KB")
}

// Markdown and mentions around a verb are not widths.
func TestExecuteJSONTemplate_KeepsPrintfText(t *testing.T) {
	for tmpl, want := range map[string]string{
		`{{printf "*%s*" .}}`:                           "*web*",
		`{{printf "**%s** %s" . "x"}}`:                  "**web** x",
		`{{printf "<@&123456789012345678> %s" .}}`:      "<@&123456789012345678> web",
		`{{printf "%-5s|%.2f|100%% *" . 1.5}}`:          "web  |1.50|100% *",
		`{{printf "%[2]s 99999999999999 %[1]s" . "x"}}`: "x 99999999999999 web",
	} {
		out, err := executeJSONTemplate(tmpl, "web")
		require.NoError(t, err, tmpl)
		assert.Equal(t, want, string(out))
	}
}

// A log line at its own cap still fits, even when every byte is escaped.
func TestExecuteJSONTemplate_KeepsTheLongestLogLine(t *testing.T) {
	line := strings.Repeat("<", 1<<20)
	out, err := executeJSONTemplate(`{"text":"{{range $k, $v := .}}{{printf "%s: %s" $k $v}}{{html $v}}{{end}}"}`, map[string]any{"m": line})
	if err != nil { // the quotes above end the JSON string, so it runs as raw text
		t.Fatal(err)
	}
	assert.Contains(t, string(out), line)
}

func TestTemplatesPrintLargeNumbersAsDigits(t *testing.T) {
	data := newTemplateData(types.Notification{
		Log: &types.NotificationLog{Message: map[string]any{
			"id": 1234567.0, "req": map[string]any{"ts": 1766456789012.0}, "sizes": []any{1048576.0}, "none": nil,
			"order": int64(1872934567890123457),
		}},
		Stat: &types.NotificationStat{CPUPercent: 91.5, MemoryUsage: 134217728},
	})
	for template, want := range map[string]string{
		`{{ .Log.Message.id }}`:                             "1234567",
		`{{ .Log.Message.req.ts }}`:                         "1766456789012",
		`{{ .Log.Message.sizes }}`:                          "[1048576]",
		`{{ print .Log.Message.id }}`:                       "1234567",
		`{{ .Log.Message.order }}`:                          "1872934567890123457",
		`{{ printf "%d" .Log.Message.order }}`:              "1872934567890123457",
		`{{ printf "%.0f" .Log.Message.order }}`:            "1872934567890123520",
		`{{ printf "%s" .Log.Message.order }}`:              "1872934567890123457",
		`{{ printf "%q" .Log.Message.order }}`:              `"1872934567890123457"`,
		`{{ printf "%.1f" .Log.Message.id }}`:               "1234567.0",
		`{{ if gt .Log.Message.id 5.0 }}yes{{ end }}`:       "yes",
		`{{ if eq .Log.Message.id 1234567.0 }}yes{{ end }}`: "yes",
		`{{ .Stat.MemoryUsage }} {{ .Stat.CPUPercent }}`:    "134217728 91.5",
		`{{ printf "%.0f" .Stat.MemoryUsage }}`:             "134217728",
		`{{ with .Event }}{{ .Name }}{{ else }}no{{ end }}`: "no",
	} {
		out, err := executeJSONTemplate(template, data)
		require.NoError(t, err, template)
		assert.Equal(t, want, string(out), template)
	}
}

func TestJSONTemplateSendsNumbersAsTyped(t *testing.T) {
	out, err := executeJSONTemplate(`{"channel":1872934567890123457,"price":10.50,"text":"{{ . }}"}`, "hi")
	require.NoError(t, err)
	assert.Equal(t, `{"channel":1872934567890123457,"price":10.50,"text":"hi"}`, string(out))
}

func TestSendTest_Redirects(t *testing.T) {
	tests := []struct {
		status    int
		success   bool
		delivered bool
	}{
		// the client turns a redirected POST into a GET without a body, except for 307 and 308
		{status: http.StatusMovedPermanently, success: false, delivered: false},
		{status: http.StatusFound, success: true, delivered: false},
		{status: http.StatusPermanentRedirect, success: true, delivered: true},
	}
	for _, tt := range tests {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			var body []byte
			mux := http.NewServeMux()
			mux.Handle("/old", http.RedirectHandler("/new", tt.status))
			mux.HandleFunc("/new", func(_ http.ResponseWriter, r *http.Request) {
				body, _ = io.ReadAll(r.Body)
			})
			server := httptest.NewServer(mux)
			defer server.Close()

			w, err := NewWebhookDispatcher("test", server.URL+"/old", "", nil)
			require.NoError(t, err)
			w.client.Transport = server.Client().Transport // safeDialContext refuses loopback

			result := w.SendTest(t.Context(), newTestNotification("disk full"))
			assert.Equal(t, tt.success, result.Success)
			assert.Equal(t, tt.delivered, strings.Contains(string(body), "disk full"))
			if !tt.success {
				assert.Equal(t, tt.status, result.StatusCode)
			}
		})
	}
}

func TestSendTest_ContentType(t *testing.T) {
	tests := []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{name: "default", headers: map[string]string{"X-Title": "alert"}, want: "application/json"},
		{name: "custom", headers: map[string]string{"content-type": "text/plain"}, want: "text/plain"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got string
			server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = r.Header.Get("Content-Type")
			}))
			defer server.Close()

			w, err := NewWebhookDispatcher("test", server.URL, "{{ .Detail }}", tt.headers)
			require.NoError(t, err)
			w.client.Transport = server.Client().Transport // safeDialContext refuses loopback

			require.True(t, w.SendTest(t.Context(), newTestNotification("disk full")).Success)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestSendTest_HostHeader(t *testing.T) {
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = r.Host
	}))
	defer server.Close()

	w, err := NewWebhookDispatcher("test", server.URL, "", map[string]string{"host": "ntfy.example.com"})
	require.NoError(t, err)
	w.client.Transport = server.Client().Transport // safeDialContext refuses loopback

	require.True(t, w.SendTest(t.Context(), newTestNotification("disk full")).Success)
	assert.Equal(t, "ntfy.example.com", got)
}
