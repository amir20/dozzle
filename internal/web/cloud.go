package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/notification"
	"github.com/amir20/dozzle/internal/notification/dispatcher"
	"github.com/rs/zerolog/log"
)

var cloudHTTPClient = &http.Client{Timeout: 10 * time.Second}

// Short, since the person unlinking waits for it.
const cloudDeleteKeyTimeout = 5 * time.Second

// cloudWebURL is the browser-facing half of Dozzle Cloud (dashboard, settings,
// the link flow). DOLIGENCE_URL is the API half and is a different host, so the
// two cannot share one variable.
func cloudWebURL() string {
	if url := os.Getenv("CLOUD_URL"); url != "" {
		return url
	}
	return "https://cloud.dozzle.dev"
}

// cloudAPIURL is the API half of Dozzle Cloud. See cloudWebURL.
func cloudAPIURL() string {
	if url := os.Getenv("DOLIGENCE_URL"); url != "" {
		return url
	}
	return "https://doligence.dozzle.dev"
}

type exchangeTokenResponse struct {
	Key       string  `json:"key"`
	Prefix    string  `json:"prefix"`
	ExpiresAt *string `json:"expiresAt,omitempty"`
}

// requireCloudRole gates every Dozzle Cloud endpoint. Linking is an
// instance-wide operation: it stores a single API key that repoints alert
// dispatch, log streaming and tool execution at one cloud account, and the
// tool path runs with the instance filter rather than the caller's, so a
// label-restricted user must not be able to link, unlink or reconfigure it.
func (h *handler) requireCloudRole(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.hasCloudRole(r) {
			log.Warn().Msg("user is not permitted to manage cloud")
			http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// hasCloudRole is the check requireCloudRole enforces, for handlers that need
// to tell the UI up front whether a role-gated route would let the caller in.
func (h *handler) hasCloudRole(r *http.Request) bool {
	if h.config.Authorization.Provider == NONE {
		return true
	}
	user := auth.UserFromContext(r.Context())
	return user != nil && user.Roles.Has(auth.Cloud)
}

func (h *handler) cloudCallback(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	from := r.URL.Query().Get("from")
	if token == "" {
		http.Error(w, "missing token parameter", http.StatusBadRequest)
		return
	}
	if !h.consumeCloudLinkState(w, r) {
		log.Warn().Msg("cloud callback without the state this browser was given, refusing to link")
		h.cloudLinkFailed(w, r)
		return
	}

	exchangeURL := fmt.Sprintf("%s/api/exchange-token", cloudAPIURL())

	client := cloudHTTPClient
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, exchangeURL, nil)
	if err != nil {
		log.Error().Err(err).Msg("Failed to create request")
		h.cloudLinkFailed(w, r)
		return
	}
	req.Header.Set("User-Agent", dispatcher.UserAgent)
	q := req.URL.Query()
	q.Set("token", token)
	req.URL.RawQuery = q.Encode()

	resp, err := client.Do(req)
	if err != nil {
		log.Error().Err(err).Msg("Failed to exchange token")
		h.cloudLinkFailed(w, r)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		log.Error().Int("status", resp.StatusCode).Str("body", string(body)).Msg("Token exchange failed")
		h.cloudLinkFailed(w, r)
		return
	}

	var tokenResp exchangeTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		log.Error().Err(err).Msg("Failed to decode token response")
		h.cloudLinkFailed(w, r)
		return
	}

	if tokenResp.Key == "" {
		log.Error().Msg("Empty key received")
		h.cloudLinkFailed(w, r)
		return
	}

	var expiresAt *time.Time
	if tokenResp.ExpiresAt != nil {
		parsed, err := time.Parse(time.RFC3339, *tokenResp.ExpiresAt)
		if err != nil {
			log.Warn().Err(err).Str("expiresAt", *tokenResp.ExpiresAt).Msg("Failed to parse expiresAt, ignoring")
		} else {
			expiresAt = &parsed
		}
	}

	// Save cloud config (also creates the cloud dispatcher and broadcasts to agents)
	cc := &notification.CloudConfig{
		APIKey:    tokenResp.Key,
		Prefix:    tokenResp.Prefix,
		ExpiresAt: expiresAt,
	}
	h.hostService.SetCloudConfig(cc)

	// Drop any existing connection so a relink with a new key takes effect
	// immediately instead of riding out the old stream.
	if h.config.Cloud.OnUpdate != nil {
		h.config.Cloud.OnUpdate()
	}
	if h.config.Cloud.OnSetup != nil {
		h.config.Cloud.OnSetup()
	}

	base := basePrefix(h.config.Base)
	var redirectURL string
	if from == "notifications" {
		redirectURL = fmt.Sprintf("%s/notifications#cloudLinked", base)
	} else {
		redirectURL = fmt.Sprintf("%s/#cloudLinked", base)
	}
	http.Redirect(w, r, redirectURL, http.StatusFound)
}

// cloudLinkFailed sends the browser back to the home page, which says so and lets
// the person try again. The address is fixed: nothing from the request or from
// Cloud's answer goes in it.
func (h *handler) cloudLinkFailed(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, basePrefix(h.config.Base)+"/#cloudLinkFailed", http.StatusFound)
}

// cloudPlan is the part of Cloud's status this server acts on.
type cloudPlan struct {
	Name string `json:"name"`
	// Decided by Cloud. Nil from a Cloud older than the field, which falls back
	// to the names that were paid when it shipped.
	Paid *bool `json:"paid"`
}

func (p cloudPlan) isPaid() bool {
	if p.Paid != nil {
		return *p.Paid
	}
	return p.Name == "pro" || p.Name == "team"
}

func (h *handler) cloudStatus(w http.ResponseWriter, r *http.Request) {
	cc := h.hostService.CloudConfig()
	if cc == nil || cc.APIKey == "" {
		writeError(w, http.StatusNotFound, "no cloud configuration")
		return
	}
	apiKey := cc.APIKey

	statusURL := fmt.Sprintf("%s/api/status", cloudAPIURL())

	client := cloudHTTPClient
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, statusURL, nil)
	if err != nil {
		log.Error().Err(err).Msg("Failed to create cloud status request")
		writeError(w, http.StatusInternalServerError, "failed to create request")
		return
	}
	req.Header.Set("User-Agent", dispatcher.UserAgent)
	req.Header.Set("X-API-Key", apiKey)

	resp, err := client.Do(req)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch cloud status")
		writeError(w, http.StatusBadGateway, "failed to fetch cloud status")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		log.Warn().Int("status", resp.StatusCode).Str("body", string(body)).Msg("Cloud status check failed")
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			writeError(w, resp.StatusCode, "cloud API key is invalid or expired")
		} else {
			writeError(w, http.StatusBadGateway, "cloud service is temporarily unavailable")
		}
		return
	}

	// A 200 proves the API key is valid, so clear any auth circuit breaker the
	// notification dispatcher tripped on a prior 401/403.
	h.hostService.ResetCloudDispatcherBreaker()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Error().Err(err).Msg("Failed to read cloud status response")
		writeError(w, http.StatusBadGateway, "failed to read cloud status")
		return
	}

	var statusResp struct {
		Plan cloudPlan `json:"plan"`
	}
	// Re-establish the connection after an upgrade to any paid plan.
	if json.Unmarshal(body, &statusResp) == nil && statusResp.Plan.isPaid() {
		if h.config.Cloud.OnSetup != nil {
			h.config.Cloud.OnSetup()
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(body)
}

type cloudConfigResponse struct {
	Prefix     string  `json:"prefix"`
	ExpiresAt  *string `json:"expiresAt,omitempty"`
	Linked     bool    `json:"linked"`
	StreamLogs bool    `json:"streamLogs"`
}

// cloudConfigPayload is what /api/cloud/config answers with, and what the shell
// inlines so the page does not have to ask. It reads straight out of memory, so
// serving it with the HTML costs nothing. nil means this instance is not linked.
func (h *handler) cloudConfigPayload() *cloudConfigResponse {
	cc := h.hostService.CloudConfig()
	if cc == nil {
		return nil
	}

	resp := &cloudConfigResponse{
		Prefix:     cc.Prefix,
		Linked:     true,
		StreamLogs: cc.StreamLogsEnabled(),
	}
	if cc.ExpiresAt != nil {
		s := cc.ExpiresAt.Format(time.RFC3339)
		resp.ExpiresAt = &s
	}
	return resp
}

func (h *handler) cloudConfig(w http.ResponseWriter, r *http.Request) {
	resp := h.cloudConfigPayload()
	if resp == nil {
		writeError(w, http.StatusNotFound, "no cloud configuration")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(resp)
}

type updateCloudConfigRequest struct {
	StreamLogs *bool `json:"streamLogs,omitempty"`
}

func (h *handler) updateCloudConfig(w http.ResponseWriter, r *http.Request) {
	cc := h.hostService.CloudConfig()
	if cc == nil {
		writeError(w, http.StatusNotFound, "no cloud configuration")
		return
	}

	var req updateCloudConfigRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.StreamLogs != nil {
		h.hostService.SetCloudStreamLogs(*req.StreamLogs)
		// Drop the active cloud connection so the new flag is picked up on
		// the next dial — a streamer may need to start or stop.
		if h.config.Cloud.OnUpdate != nil {
			h.config.Cloud.OnUpdate()
		}
	}

	w.WriteHeader(http.StatusNoContent)
}

// deleteCloudKey asks Cloud to delete this instance and its API key. Only an
// attempt: whatever comes back, the caller unlinks locally.
func (h *handler) deleteCloudKey(ctx context.Context, apiKey string) {
	ctx, cancel := context.WithTimeout(ctx, cloudDeleteKeyTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, fmt.Sprintf("%s/api/key", cloudAPIURL()), nil)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to create request to delete the cloud API key")
		return
	}
	if h.config.Cloud.Identity != nil {
		for name, value := range h.config.Cloud.Identity() {
			req.Header.Set(name, value)
		}
	}
	req.Header.Set("User-Agent", dispatcher.UserAgent)
	req.Header.Set("X-API-Key", apiKey)

	resp, err := cloudHTTPClient.Do(req)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to delete the cloud API key, unlinking here only")
		return
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNoContent:
		log.Debug().Msg("Deleted the cloud API key")
	case http.StatusConflict:
		log.Info().Msg("Another Dozzle uses the same cloud API key, unlinking here only")
	case http.StatusUnauthorized, http.StatusNotFound:
		// The key is already gone, or this Cloud is older than the endpoint.
		log.Debug().Int("status", resp.StatusCode).Msg("Cloud had no API key to delete")
	default:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		log.Warn().Int("status", resp.StatusCode).Str("body", string(body)).Msg("Failed to delete the cloud API key, unlinking here only")
	}
}

func (h *handler) deleteCloudConfig(w http.ResponseWriter, r *http.Request) {
	if cc := h.hostService.CloudConfig(); cc != nil && cc.APIKey != "" {
		// Not cut short by a closed tab: the unlink below happens either way.
		h.deleteCloudKey(context.WithoutCancel(r.Context()), cc.APIKey)
	}
	h.hostService.RemoveCloudConfig()
	// Drop the active cloud connection so the server stops seeing this
	// instance immediately, instead of riding out the existing stream with
	// a now-deleted key.
	if h.config.Cloud.OnUpdate != nil {
		h.config.Cloud.OnUpdate()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) cloudFeedback(w http.ResponseWriter, r *http.Request) {
	cc := h.hostService.CloudConfig()
	if cc == nil || cc.APIKey == "" {
		writeError(w, http.StatusNotFound, "no cloud configuration")
		return
	}

	feedbackURL := fmt.Sprintf("%s/api/feedback", cloudAPIURL())

	r.Body = http.MaxBytesReader(w, r.Body, 8<<10) // 8 KB limit

	client := cloudHTTPClient
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, feedbackURL, r.Body)
	if err != nil {
		log.Error().Err(err).Msg("Failed to create feedback request")
		writeError(w, http.StatusInternalServerError, "failed to create request")
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", dispatcher.UserAgent)
	req.Header.Set("X-API-Key", cc.APIKey)

	resp, err := client.Do(req)
	if err != nil {
		log.Error().Err(err).Msg("Failed to send feedback")
		writeError(w, http.StatusBadGateway, "failed to send feedback")
		return
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)

	w.WriteHeader(resp.StatusCode)
}
