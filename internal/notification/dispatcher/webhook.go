package dispatcher

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"text/template"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/types"
	"github.com/rs/zerolog/log"
)

// errBlockedAddress is returned when a webhook URL resolves to a blocked
// address range. Loopback and link-local addresses are refused to prevent SSRF
// against the Dozzle host's own services and cloud metadata endpoints
// (e.g. 169.254.169.254). RFC1918 private ranges are intentionally allowed —
// self-hosted webhooks (Home Assistant, internal Mattermost, etc.) commonly
// live on private LANs.
var errBlockedAddress = errors.New("webhook target resolves to a blocked address range")

// zeroNetV4 covers 0.0.0.0/8 — on Linux these route to the local host.
var zeroNetV4 = &net.IPNet{IP: net.IP{0, 0, 0, 0}, Mask: net.CIDRMask(8, 32)}

func isBlockedIP(ip net.IP) bool {
	if isBlockedBaseIP(ip) {
		return true
	}
	// IPv6 transition mechanisms (6to4, NAT64, Teredo, ISATAP, IPv4-compatible,
	// IPv4-translated) embed an arbitrary IPv4 address that none of the checks
	// above look at. Unwrap and re-check the embedded address so 2002:7f00:1::1
	// is treated as 127.0.0.1.
	return slices.ContainsFunc(EmbeddedIPv4(ip), isBlockedBaseIP)
}

func isBlockedBaseIP(ip net.IP) bool {
	if ip.IsLoopback() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsInterfaceLocalMulticast() ||
		ip.IsUnspecified() {
		return true
	}
	// 0.0.0.0/8: only 0.0.0.0 is caught by IsUnspecified; 0.x.x.x routes to
	// localhost on Linux and is abusable as an SSRF vector.
	if v4 := ip.To4(); v4 != nil && zeroNetV4.Contains(v4) {
		return true
	}
	// 255.255.255.255 limited broadcast
	if ip.Equal(net.IPv4bcast) {
		return true
	}
	return false
}

// EmbeddedIPv4 returns the IPv4 addresses carried inside an IPv6 transition
// address, or nil when the address carries none. Teredo yields two: the relay
// server and the (obfuscated) client; an ISATAP interface ID adds one more.
func EmbeddedIPv4(ip net.IP) []net.IP {
	if ip.To4() != nil {
		return nil
	}
	ip16 := ip.To16()
	if ip16 == nil {
		return nil
	}

	var out []net.IP
	// ISATAP — RFC 5214, interface ID 0000:5efe or 0200:5efe under any /64
	// prefix, IPv4 in the low 32 bits. Checked outside the switch because the
	// prefix can itself be 6to4 or Teredo.
	if (ip16[8] == 0x00 || ip16[8] == 0x02) && ip16[9] == 0x00 && ip16[10] == 0x5e && ip16[11] == 0xfe {
		out = append(out, net.IPv4(ip16[12], ip16[13], ip16[14], ip16[15]))
	}

	switch {
	// 6to4 — RFC 3056, 2002::/16, IPv4 in bytes 2-6
	case ip16[0] == 0x20 && ip16[1] == 0x02:
		return append(out, net.IPv4(ip16[2], ip16[3], ip16[4], ip16[5]))

	// NAT64 well-known prefix — RFC 6052, 64:ff9b::/96, IPv4 in the low 32 bits
	case ip16[0] == 0x00 && ip16[1] == 0x64 && ip16[2] == 0xff && ip16[3] == 0x9b &&
		isZeros(ip16[4:12]):
		return append(out, net.IPv4(ip16[12], ip16[13], ip16[14], ip16[15]))

	// Anything else in 64:ff9b::/32: the RFC 6052 well-known prefix at another
	// length, or the RFC 8215 local-use prefix 64:ff9b:1::/48. The embedded IPv4
	// sits at a position that depends on the operator's prefix length, so block
	// the whole range rather than guess.
	case ip16[0] == 0x00 && ip16[1] == 0x64 && ip16[2] == 0xff && ip16[3] == 0x9b:
		return append(out, net.IPv4zero)

	// Teredo — RFC 4380, 2001::/32. Server IPv4 in bytes 4-8, client IPv4 in
	// bytes 12-16 obfuscated by XOR with 0xff.
	case ip16[0] == 0x20 && ip16[1] == 0x01 && ip16[2] == 0x00 && ip16[3] == 0x00:
		return append(out,
			net.IPv4(ip16[4], ip16[5], ip16[6], ip16[7]),
			net.IPv4(ip16[12]^0xff, ip16[13]^0xff, ip16[14]^0xff, ip16[15]^0xff),
		)

	// IPv4-compatible — deprecated ::a.b.c.d, not unwrapped by net.IP.To4
	case isZeros(ip16[0:12]):
		return append(out, net.IPv4(ip16[12], ip16[13], ip16[14], ip16[15]))

	// IPv4-translated — RFC 2765 SIIT, ::ffff:0:a.b.c.d (::ffff:0:0/96)
	case isZeros(ip16[0:8]) && ip16[8] == 0xff && ip16[9] == 0xff && isZeros(ip16[10:12]):
		return append(out, net.IPv4(ip16[12], ip16[13], ip16[14], ip16[15]))
	}

	return out
}

func isZeros(b []byte) bool {
	for _, x := range b {
		if x != 0 {
			return false
		}
	}
	return true
}

func safeDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}

	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}

	var dialer net.Dialer
	var lastErr error
	for _, ip := range ips {
		if isBlockedIP(ip) {
			lastErr = errBlockedAddress
			continue
		}
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errBlockedAddress
	}
	return nil, lastErr
}

// UserAgent is set by the application at startup
var UserAgent = "Dozzle/head"

// WebhookDispatcher sends notifications to a webhook URL
type WebhookDispatcher struct {
	Name         string
	URL          string
	Template     *template.Template
	TemplateText string // Original template string for serialization
	Headers      map[string]string
	client       *http.Client
}

// NewWebhookDispatcher creates a new webhook dispatcher
// If templateStr is empty, the notification will be marshaled as JSON directly
//
// rawURL and header values may contain ${VAR} placeholders. They are kept as
// written, so the placeholder is what gets saved, shown and synced to agents,
// and expanded from the sending process's environment on every send. An unset
// variable is not an error here: on a multi-host setup the variable may only
// exist on the agent that does the sending.
func NewWebhookDispatcher(name, rawURL, templateStr string, headers map[string]string) (*WebhookDispatcher, error) {
	headerValues := make([]string, 0, len(headers))
	for _, v := range headers {
		headerValues = append(headerValues, v)
	}
	if err := checkEnvRefs(append(headerValues, rawURL)...); err != nil {
		return nil, err
	}
	if expanded, err := expandEnv(rawURL); err == nil {
		if err := validateWebhookURL(rawURL, expanded); err != nil {
			return nil, err
		}
	}

	w := &WebhookDispatcher{
		Name:         name,
		URL:          rawURL,
		TemplateText: templateStr,
		Headers:      headers,
		client: &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: checkRedirect,
			Transport: &http.Transport{
				DialContext:           safeDialContext,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 10 * time.Second,
				ExpectContinueTimeout: 1 * time.Second,
			},
		},
	}

	if templateStr != "" {
		if len(templateStr) > maxTemplateSource {
			return nil, fmt.Errorf("template is larger than %d KB", maxTemplateSource>>10)
		}
		tmpl, err := template.New("webhook").Parse(templateStr)
		if err != nil {
			return nil, fmt.Errorf("failed to parse template: %w", err)
		}
		w.Template = tmpl
	}

	return w, nil
}

// checkRedirect stops at a 301 to a POST. The client would follow it with a GET
// that has no body, and the 200 for that GET would count as a delivered alert.
// 307 and 308 repeat the POST. 302 and 303 can also be the answer of a webhook
// that has handled the alert, so they are followed.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if req.Response.StatusCode == http.StatusMovedPermanently && via[len(via)-1].Method == http.MethodPost {
		return http.ErrUseLastResponse
	}
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	return nil
}

// validateWebhookURL checks expanded, the URL after ${VAR} expansion. When raw
// had a placeholder the error says nothing about the input: url.Parse quotes it,
// and the error is returned to whoever edits webhooks, which would hand them the
// variable's value.
func validateWebhookURL(raw, expanded string) error {
	if raw != expanded {
		parsed, err := url.Parse(expanded)
		if err != nil {
			return errors.New("invalid webhook URL after expanding environment variables")
		}
		if scheme := strings.ToLower(parsed.Scheme); scheme != "http" && scheme != "https" {
			return errors.New("invalid webhook URL scheme after expanding environment variables: only http and https are allowed")
		}
		return nil
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid webhook URL: %w", err)
	}
	if scheme := strings.ToLower(parsed.Scheme); scheme != "http" && scheme != "https" {
		return fmt.Errorf("invalid webhook URL scheme %q: only http and https are allowed", parsed.Scheme)
	}
	return nil
}

// TestResult contains the result of a webhook test
type TestResult struct {
	Success    bool
	StatusCode int
	Error      string
}

// Send sends a notification to the webhook URL
func (w *WebhookDispatcher) Send(ctx context.Context, notification types.Notification) error {
	result := w.SendTest(ctx, notification)
	if !result.Success {
		return fmt.Errorf("webhook notification failed: %s", result.Error)
	}
	return nil
}

// Render builds the body this dispatcher would POST for notification, without sending it.
func (w *WebhookDispatcher) Render(notification types.Notification) ([]byte, error) {
	if w.Template != nil {
		payload, err := executeJSONTemplate(w.TemplateText, newTemplateData(notification))
		if err != nil {
			return nil, fmt.Errorf("failed to execute template: %w", err)
		}
		return payload, nil
	}
	payload, err := json.Marshal(notification)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal notification: %w", err)
	}
	return payload, nil
}

// SendTest sends a notification and returns detailed result for testing
func (w *WebhookDispatcher) SendTest(ctx context.Context, notification types.Notification) TestResult {
	// Only a webhook that failed validation on load is built without a client.
	if w.client == nil {
		return TestResult{Success: false, Error: "this webhook failed validation when it was loaded, edit it to fix"}
	}
	payload, err := w.Render(notification)
	if err != nil {
		return TestResult{Success: false, Error: err.Error()}
	}

	target, err := expandEnv(w.URL)
	if err != nil {
		return TestResult{Success: false, Error: fmt.Sprintf("invalid webhook URL: %v", err)}
	}
	if err := validateWebhookURL(w.URL, target); err != nil {
		return TestResult{Success: false, Error: err.Error()}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return TestResult{Success: false, Error: w.scrub(fmt.Sprintf("failed to create request: %v", err))}
	}

	// A default: a custom header can replace it, for a template that is not JSON.
	req.Header.Set("Content-Type", "application/json")
	for k, v := range w.Headers {
		expanded, err := expandEnv(v)
		if err != nil {
			return TestResult{Success: false, Error: fmt.Sprintf("invalid header %s: %v", k, err)}
		}
		if http.CanonicalHeaderKey(k) == "Host" {
			// The client ignores a Host in Header and sends the one of the URL.
			req.Host = expanded
			continue
		}
		req.Header.Set(k, expanded)
	}
	req.Header.Set("User-Agent", UserAgent)

	resp, err := w.client.Do(req)
	if err != nil {
		if errors.Is(err, errBlockedAddress) {
			return TestResult{Success: false, Error: errBlockedAddress.Error()}
		}
		if target != w.URL {
			return TestResult{Success: false, Error: "failed to send webhook to " + w.URL + ": " + sendErrorKind(err)}
		}
		if urlErr, ok := errors.AsType[*url.Error](err); ok {
			urlErr.URL = redactURL(urlErr.URL)
		}
		return TestResult{Success: false, Error: w.scrub(fmt.Sprintf("failed to send webhook: %v", err))}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Limit response body to 1MB; only used for operator-side debug logging,
		// never reflected back through the API response (would be an SSRF exfil sink).
		limitedReader := io.LimitReader(resp.Body, 1024*1024)
		responseBody, _ := io.ReadAll(limitedReader)
		log.Debug().
			Str("webhook", w.Name).
			Str("url", w.logURL(target)).
			Int("status_code", resp.StatusCode).
			Str("payload", string(payload)).
			Str("response_body", string(responseBody)).
			Msg("webhook returned non-success status code")
		return TestResult{
			Success:    false,
			StatusCode: resp.StatusCode,
			Error:      fmt.Sprintf("webhook returned status code %d", resp.StatusCode),
		}
	}

	return TestResult{Success: true, StatusCode: resp.StatusCode}
}

// logURL is the URL safe to log: the placeholder as written when the URL came
// from the environment, otherwise scheme and host.
func (w *WebhookDispatcher) logURL(target string) string {
	if target != w.URL {
		return w.URL
	}
	return w.scrub(redactURL(target))
}

// sendErrorKind describes a failed request without quoting it. It is used when
// the URL came from the environment: the error text names the host, and a value
// containing "/", "@" or %XX escapes can put any part of it there, so nothing
// from the error itself is safe to return.
func sendErrorKind(err error) string {
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return "could not resolve host"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "request timed out"
	}
	if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
		return "request timed out"
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "connection refused"
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return "TLS certificate verification failed"
	}
	return "request failed"
}

// scrub removes the values of variables referenced in the URL and headers from msg.
func (w *WebhookDispatcher) scrub(msg string) string {
	refs := make([]string, 0, len(w.Headers)+1)
	refs = append(refs, w.URL)
	for _, v := range w.Headers {
		refs = append(refs, v)
	}
	return scrubEnv(msg, refs...)
}

// templateData is a notification whose large numbers print as digits.
type templateData struct {
	types.Notification
	Log  *types.NotificationLog
	Stat *templateStat
}

type templateStat struct {
	types.NotificationStat
	MemoryUsage container.Number
}

func newTemplateData(n types.Notification) templateData {
	data := templateData{Notification: n}
	if n.Log != nil {
		l := *n.Log
		l.Message = container.ReadableNumbers(l.Message)
		data.Log = &l
	}
	if n.Stat != nil {
		data.Stat = &templateStat{NotificationStat: *n.Stat, MemoryUsage: container.Number(n.Stat.MemoryUsage)}
	}
	return data
}

// executeJSONTemplate parses the template as JSON, resolves Go template placeholders
// in string values, and marshals back to JSON. This ensures all values are properly
// JSON-escaped regardless of their content (e.g., log messages containing quotes or braces).
func executeJSONTemplate(templateText string, data any) ([]byte, error) {
	limits := &templateLimits{bytes: maxTemplateBytes, steps: maxTemplateSteps, text: maxTemplateText, until: time.Now().Add(maxTemplateTime)}

	if !json.Valid([]byte(templateText)) {
		// Not valid JSON — fall back to raw text/template execution
		out, err := limits.render(templateText, data)
		if err != nil {
			return nil, err
		}
		return []byte(out), nil
	}

	var structure any
	dec := json.NewDecoder(strings.NewReader(templateText))
	dec.UseNumber() // a number is sent as it was typed: a float64 changes a 19-digit id
	if err := dec.Decode(&structure); err != nil {
		return nil, err
	}

	resolved, err := resolveTemplateValues(structure, data, limits)
	if err != nil {
		return nil, err
	}

	return json.Marshal(resolved)
}

// resolveTemplateValues recursively walks a JSON structure and executes
// Go template expressions found in string values.
func resolveTemplateValues(v any, data any, limits *templateLimits) (any, error) {
	switch val := v.(type) {
	case map[string]any:
		result := make(map[string]any, len(val))
		for k, child := range val {
			resolved, err := resolveTemplateValues(child, data, limits)
			if err != nil {
				return nil, err
			}
			result[k] = resolved
		}
		return result, nil
	case []any:
		result := make([]any, len(val))
		for i, child := range val {
			resolved, err := resolveTemplateValues(child, data, limits)
			if err != nil {
				return nil, err
			}
			result[i] = resolved
		}
		return result, nil
	case string:
		if !strings.Contains(val, "{{") {
			return val, nil
		}
		out, err := limits.render(val, data)
		if err != nil {
			return nil, fmt.Errorf("template field %q: %w", val, err)
		}
		return out, nil
	default:
		return val, nil
	}
}
