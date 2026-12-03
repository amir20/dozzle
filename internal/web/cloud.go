package web

import (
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

// cloudWebURL is the browser-facing half of Dozzle Cloud (dashboard, settings,
// the link flow). DOLIGENCE_URL is the API half and is a different host, so the
// two cannot share one variable.
func cloudWebURL() string {
	if url := os.Getenv("CLOUD_URL"); url != "" {
		return url
	}
	return "https://cloud.dozzle.dev"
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
	if !h.cloudLinks.consume(r.URL.Query().Get("state"), cloudLinkOwner(r)) {
		log.Warn().Msg("cloud callback without a state this user started, refusing to link")
		http.Error(w, "this link was not started from this Dozzle, start it again from Dozzle", http.StatusForbidden)
		return
	}

	cloudURL := os.Getenv("DOLIGENCE_URL")
	if cloudURL == "" {
		cloudURL = "https://doligence.dozzle.dev"
	}

	exchangeURL := fmt.Sprintf("%s/api/exchange-token", cloudURL)

	client := cloudHTTPClient
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, exchangeURL, nil)
	if err != nil {
		log.Error().Err(err).Msg("Failed to create request")
		http.Error(w, "failed to create request", http.StatusInternalServerError)
		return
	}
	req.Header.Set("User-Agent", dispatcher.UserAgent)
	q := req.URL.Query()
	q.Set("token", token)
	req.URL.RawQuery = q.Encode()

	resp, err := client.Do(req)
	if err != nil {
		log.Error().Err(err).Msg("Failed to exchange token")
		http.Error(w, "failed to exchange token", http.StatusInternalServerError)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		log.Error().Int("status", resp.StatusCode).Str("body", string(body)).Msg("Token exchange failed")
		http.Error(w, "token exchange failed", http.StatusInternalServerError)
		return
	}

	var tokenResp exchangeTokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		log.Error().Err(err).Msg("Failed to decode token response")
		http.Error(w, "failed to decode token response", http.StatusInternalServerError)
		return
	}

	if tokenResp.Key == "" {
		log.Error().Msg("Empty key received")
		http.Error(w, "empty key received", http.StatusInternalServerError)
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

	base := h.config.Base
	if base == "/" {
		base = ""
	}

	var redirectURL string
	if from == "notifications" {
		redirectURL = fmt.Sprintf("%s/notifications#cloudLinked", base)
	} else {
		redirectURL = fmt.Sprintf("%s/#cloudLinked", base)
	}
	http.Redirect(w, r, redirectURL, http.StatusFound)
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

	cloudURL := os.Getenv("DOLIGENCE_URL")
	if cloudURL == "" {
		cloudURL = "https://doligence.dozzle.dev"
	}

	statusURL := fmt.Sprintf("%s/api/status", cloudURL)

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
	Prefix        string  `json:"prefix"`
	ExpiresAt     *string `json:"expiresAt,omitempty"`
	Linked        bool    `json:"linked"`
	StreamLogs    bool    `json:"streamLogs"`
	UploadsPaused bool    `json:"uploadsPaused,omitempty"`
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
		Prefix:        cc.Prefix,
		Linked:        true,
		StreamLogs:    cc.StreamLogsEnabled(),
		UploadsPaused: h.config.Cloud.UploadsPaused,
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

func (h *handler) deleteCloudConfig(w http.ResponseWriter, r *http.Request) {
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

	cloudURL := os.Getenv("DOLIGENCE_URL")
	if cloudURL == "" {
		cloudURL = "https://doligence.dozzle.dev"
	}

	feedbackURL := fmt.Sprintf("%s/api/feedback", cloudURL)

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
