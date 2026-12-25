package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/amir20/dozzle/internal/analytics"
	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/cache"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/notification"
	"github.com/amir20/dozzle/internal/notification/dispatcher"
	"github.com/amir20/dozzle/internal/releases"
	"github.com/amir20/dozzle/internal/web/search"
	"github.com/amir20/dozzle/types"
	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog/log"
)

// Response types for JSON serialization
type NotificationRuleResponse struct {
	ID                  int                 `json:"id"`
	Name                string              `json:"name"`
	Enabled             bool                `json:"enabled"`
	ContainerExpression string              `json:"containerExpression"`
	LogExpression       string              `json:"logExpression"`
	MetricExpression    string              `json:"metricExpression,omitempty"`
	EventExpression     string              `json:"eventExpression,omitempty"`
	Cooldown            int                 `json:"cooldown,omitempty"`
	SampleWindow        int                 `json:"sampleWindow,omitempty"`
	Immediate           bool                `json:"immediate,omitempty"`
	TriggerCount        int64               `json:"triggerCount"`
	TriggeredContainers int                 `json:"triggeredContainers"`
	LastTriggeredAt     *time.Time          `json:"lastTriggeredAt"`
	Dispatcher          *DispatcherResponse `json:"dispatcher"`
}

type DispatcherResponse struct {
	ID       int               `json:"id"`
	Name     string            `json:"name"`
	Type     string            `json:"type"`
	URL      *string           `json:"url,omitempty"`
	Template *string           `json:"template,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	Prefix   *string           `json:"prefix,omitempty"`
}

type NotificationRuleInput struct {
	Name                string `json:"name"`
	Enabled             bool   `json:"enabled"`
	DispatcherID        int    `json:"dispatcherId"`
	LogExpression       string `json:"logExpression"`
	ContainerExpression string `json:"containerExpression"`
	MetricExpression    string `json:"metricExpression,omitempty"`
	EventExpression     string `json:"eventExpression,omitempty"`
	Cooldown            int    `json:"cooldown,omitempty"`
	SampleWindow        int    `json:"sampleWindow,omitempty"`
	Immediate           bool   `json:"immediate,omitempty"`
}

type NotificationRuleUpdateInput struct {
	Name                *string `json:"name,omitempty"`
	Enabled             *bool   `json:"enabled,omitempty"`
	DispatcherID        *int    `json:"dispatcherId,omitempty"`
	LogExpression       *string `json:"logExpression,omitempty"`
	ContainerExpression *string `json:"containerExpression,omitempty"`
	MetricExpression    *string `json:"metricExpression,omitempty"`
	EventExpression     *string `json:"eventExpression,omitempty"`
	Cooldown            *int    `json:"cooldown,omitempty"`
	SampleWindow        *int    `json:"sampleWindow,omitempty"`
	Immediate           *bool   `json:"immediate,omitempty"`
}

type DispatcherInput struct {
	Name     string            `json:"name"`
	Type     string            `json:"type"`
	URL      *string           `json:"url,omitempty"`
	Template *string           `json:"template,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
}

type PreviewInput struct {
	ContainerExpression string  `json:"containerExpression"`
	LogExpression       *string `json:"logExpression,omitempty"`
	MetricExpression    *string `json:"metricExpression,omitempty"`
	EventExpression     *string `json:"eventExpression,omitempty"`
	SampleWindow        int     `json:"sampleWindow,omitempty"`
}

type PreviewResult struct {
	ContainerError    *string               `json:"containerError,omitempty"`
	LogError          *string               `json:"logError,omitempty"`
	MetricError       *string               `json:"metricError,omitempty"`
	EventError        *string               `json:"eventError,omitempty"`
	MatchedContainers []container.Container `json:"matchedContainers"`
	MatchedLogs       []container.LogEvent  `json:"matchedLogs"`
	TotalLogs         int                   `json:"totalLogs"`
	MessageKeys       []string              `json:"messageKeys,omitempty"`
	// ScannedContainers is how many of the matched containers were actually read for logs.
	// The scan is capped so a broad container filter can't stall the form.
	ScannedContainers int            `json:"scannedContainers"`
	LogWindowSeconds  int            `json:"logWindowSeconds"`
	MetricSamples     []MetricSample `json:"metricSamples,omitempty"`
	EventSamples      []EventSample  `json:"eventSamples,omitempty"`
}

// MetricSample is a per-container dry run of the metric expression against the stats Dozzle
// already has buffered. It lets the alert form show what the rule would do right now instead
// of only whether the expression compiles.
type MetricSample struct {
	ContainerID    string  `json:"containerId"`
	Name           string  `json:"name"`
	Host           string  `json:"host"`
	CPU            float64 `json:"cpu"`
	Memory         float64 `json:"memory"`
	MemoryUsage    float64 `json:"memoryUsage"`
	Matches        bool    `json:"matches"`
	MatchedSamples int     `json:"matchedSamples"`
	TotalSamples   int     `json:"totalSamples"`
	WouldTrigger   bool    `json:"wouldTrigger"`
}

// EventSample is one representative container event from previewEventCatalog, tagged with
// whether the event expression matches it. Docker events aren't retained anywhere, so this is
// a dry run against realistic samples rather than against history.
type EventSample struct {
	Name       string            `json:"name"`
	Attributes map[string]string `json:"attributes,omitempty"`
	Matches    bool              `json:"matches"`
}

type TestWebhookInput struct {
	URL      string            `json:"url"`
	Template *string           `json:"template,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
}

type TestWebhookResult struct {
	Success    bool    `json:"success"`
	StatusCode *int    `json:"statusCode,omitempty"`
	Error      *string `json:"error,omitempty"`
	// Unsupported lists the alert kinds (log, metric, event) the template fails to render.
	Unsupported []string `json:"unsupported,omitempty"`
}

// Helper functions
func subscriptionToResponse(sub *notification.Subscription, dispatchers []notification.DispatcherConfig, agentStats map[int]types.SubscriptionStats) *NotificationRuleResponse {
	var lastTriggeredAt *time.Time
	if t := sub.LastTriggeredAt.Load(); t != nil && !t.IsZero() {
		lastTriggeredAt = t
	}

	triggerCount := sub.TriggerCount.Load()
	triggeredContainers := sub.TriggeredContainersCount()

	// Merge agent stats if available
	if as, ok := agentStats[sub.ID]; ok {
		triggerCount += as.TriggerCount

		if as.LastTriggeredAt != nil && (lastTriggeredAt == nil || as.LastTriggeredAt.After(*lastTriggeredAt)) {
			lastTriggeredAt = as.LastTriggeredAt
		}

		// Count unique container IDs from agents (deduplicated with local)
		agentContainerSet := make(map[string]struct{}, len(as.TriggeredContainerIDs))
		for _, id := range as.TriggeredContainerIDs {
			agentContainerSet[id] = struct{}{}
		}
		// Subtract containers already counted locally
		if sub.TriggeredContainerIDs != nil {
			sub.TriggeredContainerIDs.Range(func(id string, _ struct{}) bool {
				delete(agentContainerSet, id)
				return true
			})
		}
		triggeredContainers += len(agentContainerSet)
	}

	var disp *DispatcherResponse
	for _, d := range dispatchers {
		if d.ID == sub.DispatcherID {
			disp = dispatcherConfigToResponse(&d)
			break
		}
	}

	return &NotificationRuleResponse{
		ID:                  sub.ID,
		Name:                sub.Name,
		Enabled:             sub.Enabled,
		Dispatcher:          disp,
		LogExpression:       sub.LogExpression,
		ContainerExpression: sub.ContainerExpression,
		MetricExpression:    sub.MetricExpression,
		EventExpression:     sub.EventExpression,
		Cooldown:            sub.Cooldown,
		SampleWindow:        sub.SampleWindow,
		Immediate:           sub.Immediate,
		TriggerCount:        triggerCount,
		LastTriggeredAt:     lastTriggeredAt,
		TriggeredContainers: triggeredContainers,
	}
}

func dispatcherConfigToResponse(d *notification.DispatcherConfig) *DispatcherResponse {
	var url *string
	if d.URL != "" {
		url = &d.URL
	}
	var template *string
	if d.Template != "" {
		template = &d.Template
	}
	var headers map[string]string
	if len(d.Headers) > 0 {
		headers = d.Headers
	}
	var prefix *string
	if d.Prefix != "" {
		prefix = &d.Prefix
	}
	return &DispatcherResponse{
		ID:       d.ID,
		Name:     d.Name,
		Type:     d.Type,
		URL:      url,
		Template: template,
		Headers:  headers,
		Prefix:   prefix,
	}
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Error().Err(err).Msg("failed to encode JSON response")
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// Notification Rules handlers
func (h *handler) listNotificationRules(w http.ResponseWriter, r *http.Request) {
	subscriptions := h.hostService.Subscriptions()
	dispatchers := h.hostService.Dispatchers()
	agentStats := h.hostService.FetchAgentNotificationStats()
	rules := make([]*NotificationRuleResponse, len(subscriptions))
	for i, sub := range subscriptions {
		rules[i] = subscriptionToResponse(sub, dispatchers, agentStats)
	}
	writeJSON(w, http.StatusOK, rules)
}

func (h *handler) getNotificationRule(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	dispatchers := h.hostService.Dispatchers()
	agentStats := h.hostService.FetchAgentNotificationStats()
	for _, sub := range h.hostService.Subscriptions() {
		if sub.ID == id {
			writeJSON(w, http.StatusOK, subscriptionToResponse(sub, dispatchers, agentStats))
			return
		}
	}
	writeError(w, http.StatusNotFound, "notification rule not found")
}

func (h *handler) createNotificationRule(w http.ResponseWriter, r *http.Request) {
	var input NotificationRuleInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	sub := &notification.Subscription{
		Name:                input.Name,
		Enabled:             input.Enabled,
		DispatcherID:        input.DispatcherID,
		LogExpression:       input.LogExpression,
		ContainerExpression: input.ContainerExpression,
		MetricExpression:    input.MetricExpression,
		EventExpression:     input.EventExpression,
		Cooldown:            input.Cooldown,
		SampleWindow:        input.SampleWindow,
		Immediate:           input.Immediate,
	}

	if err := h.hostService.AddSubscription(sub); err != nil {
		writeNotificationError(w, err)
		return
	}

	analytics.Count("rules.create")
	writeJSON(w, http.StatusCreated, subscriptionToResponse(sub, h.hostService.Dispatchers(), nil))
}

func (h *handler) replaceNotificationRule(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	var input NotificationRuleInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	sub := &notification.Subscription{
		ID:                  id,
		Name:                input.Name,
		Enabled:             input.Enabled,
		DispatcherID:        input.DispatcherID,
		LogExpression:       input.LogExpression,
		ContainerExpression: input.ContainerExpression,
		MetricExpression:    input.MetricExpression,
		EventExpression:     input.EventExpression,
		Cooldown:            input.Cooldown,
		SampleWindow:        input.SampleWindow,
		Immediate:           input.Immediate,
	}

	if err := h.hostService.ReplaceSubscription(sub); err != nil {
		writeNotificationError(w, err)
		return
	}

	analytics.Count("rules.edit")
	writeJSON(w, http.StatusOK, subscriptionToResponse(sub, h.hostService.Dispatchers(), nil))
}

func (h *handler) updateNotificationRule(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	var input NotificationRuleUpdateInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	updates := make(map[string]any)
	if input.Name != nil {
		updates["name"] = *input.Name
	}
	if input.Enabled != nil {
		updates["enabled"] = *input.Enabled
	}
	if input.DispatcherID != nil {
		updates["dispatcherId"] = *input.DispatcherID
	}
	if input.LogExpression != nil {
		updates["logExpression"] = *input.LogExpression
	}
	if input.ContainerExpression != nil {
		updates["containerExpression"] = *input.ContainerExpression
	}
	if input.MetricExpression != nil {
		updates["metricExpression"] = *input.MetricExpression
	}
	if input.EventExpression != nil {
		updates["eventExpression"] = *input.EventExpression
	}
	if input.Cooldown != nil {
		updates["cooldown"] = *input.Cooldown
	}
	if input.SampleWindow != nil {
		updates["sampleWindow"] = *input.SampleWindow
	}
	if input.Immediate != nil {
		updates["immediate"] = *input.Immediate
	}

	if err := h.hostService.UpdateSubscription(id, updates); err != nil {
		writeNotificationError(w, err)
		return
	}

	// Fetch the updated subscription
	dispatchers := h.hostService.Dispatchers()
	agentStats := h.hostService.FetchAgentNotificationStats()
	for _, sub := range h.hostService.Subscriptions() {
		if sub.ID == id {
			analytics.Count("rules.edit")
			writeJSON(w, http.StatusOK, subscriptionToResponse(sub, dispatchers, agentStats))
			return
		}
	}

	writeError(w, http.StatusNotFound, "notification rule not found")
}

func (h *handler) deleteNotificationRule(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	if err := h.hostService.RemoveSubscription(id); err != nil {
		writeNotificationError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Dispatcher handlers
func (h *handler) listDispatchers(w http.ResponseWriter, r *http.Request) {
	dispatchers := h.hostService.Dispatchers()
	result := make([]*DispatcherResponse, len(dispatchers))
	for i, d := range dispatchers {
		result[i] = dispatcherConfigToResponse(&d)
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *handler) getDispatcher(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	for _, d := range h.hostService.Dispatchers() {
		if d.ID == id {
			writeJSON(w, http.StatusOK, dispatcherConfigToResponse(&d))
			return
		}
	}
	writeError(w, http.StatusNotFound, "dispatcher not found")
}

func (h *handler) createDispatcher(w http.ResponseWriter, r *http.Request) {
	var input DispatcherInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var d dispatcher.Dispatcher
	switch input.Type {
	case "webhook":
		url := ""
		if input.URL != nil {
			url = *input.URL
		}
		templateStr := ""
		if input.Template != nil {
			templateStr = *input.Template
		}
		webhook, err := dispatcher.NewWebhookDispatcher(input.Name, url, templateStr, input.Headers)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		d = webhook
	default:
		writeError(w, http.StatusBadRequest, "unknown dispatcher type")
		return
	}

	id, err := h.hostService.AddDispatcher(d)
	if err != nil {
		writeNotificationError(w, err)
		return
	}

	resp := &DispatcherResponse{
		ID:       id,
		Name:     input.Name,
		Type:     input.Type,
		URL:      input.URL,
		Template: input.Template,
	}
	if len(input.Headers) > 0 {
		resp.Headers = input.Headers
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (h *handler) updateDispatcher(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	var input DispatcherInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var d dispatcher.Dispatcher
	switch input.Type {
	case "webhook":
		url := ""
		if input.URL != nil {
			url = *input.URL
		}
		templateStr := ""
		if input.Template != nil {
			templateStr = *input.Template
		}
		webhook, err := dispatcher.NewWebhookDispatcher(input.Name, url, templateStr, input.Headers)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		d = webhook
	default:
		writeError(w, http.StatusBadRequest, "unknown dispatcher type")
		return
	}

	if err := h.hostService.UpdateDispatcher(id, d); err != nil {
		writeNotificationError(w, err)
		return
	}

	resp := &DispatcherResponse{
		ID:       id,
		Name:     input.Name,
		Type:     input.Type,
		URL:      input.URL,
		Template: input.Template,
	}
	if len(input.Headers) > 0 {
		resp.Headers = input.Headers
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *handler) deleteDispatcher(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	if err := h.hostService.RemoveDispatcher(id); err != nil {
		writeNotificationError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeNotificationError answers 500 when the change could not be saved and 400
// when the rule itself was rejected.
func writeNotificationError(w http.ResponseWriter, err error) {
	if errors.Is(err, notification.ErrSave) {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

// requireNotificationsRole gates the notification rule and dispatcher APIs.
// Rules stream log lines from whatever containers their expression matches and
// dispatchers hold the destinations (and their secrets), neither of which is
// scoped per user, so this is a role rather than a label check.
func (h *handler) requireNotificationsRole(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.config.Authorization.Provider != NONE {
			user := auth.UserFromContext(r.Context())
			if user == nil || !user.Roles.Has(auth.Notifications) {
				log.Warn().Msg("user is not permitted to manage notifications")
				http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

const (
	// previewLogWindow is how far back the log preview reads. Kept in the response so the
	// form can describe the window it is showing without hardcoding a duplicate value.
	previewLogWindow = 2 * time.Hour
	// previewMaxLogs is how many matching log lines are returned as examples.
	previewMaxLogs = 10
	// previewMaxLogContainers caps how many matched containers are read for logs. A filter
	// like `state == "running"` can match hundreds of containers and reading all of them
	// would block the drawer for the full request timeout.
	previewMaxLogContainers = 10
	// previewMaxMetricSamples caps how many per-container metric rows are returned.
	previewMaxMetricSamples = 20
)

// previewEventCatalog is a set of representative container events used to dry-run event
// expressions. Docker events are not retained anywhere, so instead of showing nothing until
// an event happens, the form shows which of these an expression would match. Names are the
// ones the event listener allows through, with health events already normalized.
var previewEventCatalog = []types.NotificationEvent{
	{Name: "start"},
	{Name: "stop"},
	{Name: "die", Attributes: map[string]string{"exitCode": "0"}},
	{Name: "die", Attributes: map[string]string{"exitCode": "1"}},
	{Name: "restart"},
	{Name: "kill", Attributes: map[string]string{"signal": "SIGKILL"}},
	{Name: "oom"},
	{Name: "destroy"},
	{Name: "health_status", Attributes: map[string]string{"healthStatus": "healthy"}},
	{Name: "health_status", Attributes: map[string]string{"healthStatus": "unhealthy"}},
	{Name: notification.UpdateEventName, Attributes: map[string]string{"source": container.UpdateSourceSchedule, "rolledBack": "false"}},
	{Name: notification.UpdateEventName, Attributes: map[string]string{"source": container.UpdateSourceSchedule, "rolledBack": "true"}},
	{Name: notification.UpdateAvailableEventName, Attributes: map[string]string{"image": "nginx:latest", "currentVersion": "1.27.0", "latestVersion": "1.27.1"}},
}

// previewEventSamples evaluates the event expression against previewEventCatalog.
func previewEventSamples(sub *notification.Subscription) []EventSample {
	if sub.EventProgram == nil {
		return nil
	}

	samples := make([]EventSample, 0, len(previewEventCatalog))
	for _, event := range previewEventCatalog {
		event.Timestamp = time.Now()
		if event.Attributes == nil {
			// Expressions that index attributes must not blow up on the events that carry none.
			event.Attributes = map[string]string{}
		}
		samples = append(samples, EventSample{
			Name:       event.Name,
			Attributes: event.Attributes,
			Matches:    sub.MatchesEvent(event),
		})
	}
	return samples
}

// previewMetricSamples replays the metric expression over the stats already buffered for each
// matched container. WouldTrigger mirrors Subscription.RecordMetricSample: a full sample window
// where at least 80% of samples match. CPU is normalized by core count with the same rule the
// alert path uses, so cpu means the same thing in the preview and in a real alert.
func previewMetricSamples(sub *notification.Subscription, containers []container.Container, hosts map[string]container.Host, sampleWindow int) []MetricSample {
	if sub.MetricProgram == nil || len(containers) == 0 {
		return nil
	}

	window := (&notification.Subscription{SampleWindow: sampleWindow}).GetSampleWindowSeconds()
	samples := make([]MetricSample, 0, len(containers))

	for _, c := range containers {
		sample := MetricSample{ContainerID: c.ID, Name: c.Name, Host: c.Host}

		if c.Stats != nil {
			stats := c.Stats.Data()
			if len(stats) > window {
				stats = stats[len(stats)-window:]
			}

			mounts := notification.FromContainerMounts(c)
			hostCPUs := hosts[c.Host].NCPU
			for _, stat := range stats {
				sample.Matches = sub.MatchesMetric(types.NotificationStat{
					CPUPercent:    notification.NormalizeCPUPercent(stat.CPUPercent, c.CPULimit, hostCPUs),
					MemoryPercent: stat.MemoryPercent,
					MemoryUsage:   stat.MemoryUsage,
					Mounts:        mounts,
				})
				if sample.Matches {
					sample.MatchedSamples++
				}
			}

			sample.TotalSamples = len(stats)
			if len(stats) > 0 {
				latest := stats[len(stats)-1]
				sample.CPU = notification.NormalizeCPUPercent(latest.CPUPercent, c.CPULimit, hostCPUs)
				sample.Memory = latest.MemoryPercent
				sample.MemoryUsage = latest.MemoryUsage
			}

			if window <= 1 {
				sample.WouldTrigger = sample.Matches
			} else {
				sample.WouldTrigger = sample.TotalSamples >= window &&
					float64(sample.MatchedSamples)/float64(sample.TotalSamples) >= 0.8
			}
		}

		samples = append(samples, sample)
	}

	// Surface the containers closest to firing first, so a long list stays useful when truncated.
	sort.SliceStable(samples, func(i, j int) bool {
		a, b := samples[i], samples[j]
		if a.WouldTrigger != b.WouldTrigger {
			return a.WouldTrigger
		}
		if a.Matches != b.Matches {
			return a.Matches
		}
		if a.MatchedSamples != b.MatchedSamples {
			return a.MatchedSamples > b.MatchedSamples
		}
		return a.Name < b.Name
	})

	if len(samples) > previewMaxMetricSamples {
		samples = samples[:previewMaxMetricSamples]
	}
	return samples
}

// Preview and test handlers
func (h *handler) previewExpression(w http.ResponseWriter, r *http.Request) {
	var input PreviewInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	result := &PreviewResult{
		MatchedContainers: []container.Container{},
		MatchedLogs:       []container.LogEvent{},
	}

	sub := &notification.Subscription{
		ContainerExpression: input.ContainerExpression,
	}
	if input.LogExpression != nil {
		sub.LogExpression = *input.LogExpression
	}
	if input.MetricExpression != nil {
		sub.MetricExpression = *input.MetricExpression
	}
	if input.EventExpression != nil && *input.EventExpression != "" {
		sub.EventExpression = *input.EventExpression
	}

	// Compile container expression
	if sub.ContainerExpression != "" {
		program, err := notification.CompileContainerExpression(sub.ContainerExpression)
		if err != nil {
			errStr := err.Error()
			result.ContainerError = &errStr
		} else {
			sub.ContainerProgram = program
		}
	}

	// Compile log expression
	if sub.LogExpression != "" {
		program, err := notification.CompileLogExpression(sub.LogExpression)
		if err != nil {
			errStr := err.Error()
			result.LogError = &errStr
		} else {
			sub.LogProgram = program
		}
	}

	// Compile metric expression
	if sub.MetricExpression != "" {
		program, err := notification.CompileMetricExpression(sub.MetricExpression)
		if err != nil {
			errStr := err.Error()
			result.MetricError = &errStr
		} else {
			sub.MetricProgram = program
		}
	}

	if sub.EventExpression != "" {
		program, err := notification.CompileEventExpression(sub.EventExpression)
		if err != nil {
			errStr := err.Error()
			result.EventError = &errStr
		} else {
			sub.EventProgram = program
		}
	}

	// Find matching running containers
	var hosts map[string]container.Host
	if sub.ContainerProgram != nil {
		containers, _ := h.hostService.ListAllContainers(h.resolveLabels(r))
		hosts = make(map[string]container.Host)
		for _, host := range h.hostService.Hosts() {
			hosts[host.ID] = host
		}
		for _, c := range containers {
			if c.State != "running" {
				continue
			}
			host, ok := hosts[c.Host]
			if !ok {
				host = container.Host{ID: c.Host}
			}
			nc := notification.FromContainerModel(c, host)
			if sub.MatchesContainer(nc) {
				result.MatchedContainers = append(result.MatchedContainers, c)
			}
		}
	}

	// Dry-run the metric expression against buffered stats, and the event expression against
	// a catalog of representative events. Neither needs a live subscription, so both give the
	// form something concrete to show the moment the expression compiles.
	result.MetricSamples = previewMetricSamples(sub, result.MatchedContainers, hosts, input.SampleWindow)
	result.EventSamples = previewEventSamples(sub)

	// Fetch real logs from matched containers
	result.LogWindowSeconds = int(previewLogWindow / time.Second)
	if len(result.MatchedContainers) > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		totalMatched := 0
		keySet := make(map[string]struct{})

		scanned := result.MatchedContainers
		if len(scanned) > previewMaxLogContainers {
			scanned = scanned[:previewMaxLogContainers]
		}
		result.ScannedContainers = len(scanned)

		for _, c := range scanned {
			containerService, err := h.hostService.FindContainer(c.Host, c.ID, h.resolveLabels(r))
			if err != nil {
				continue
			}

			from := time.Now().Add(-previewLogWindow)
			to := time.Now()

			logChan, err := containerService.LogsBetweenDates(ctx, from, to, container.STDALL)
			if err != nil {
				continue
			}

			for logEvent := range logChan {
				if logEvent == nil {
					continue
				}

				// Collect message keys from structured logs
				switch m := logEvent.Message.(type) {
				case container.Fields[any]:
					for _, pair := range m {
						keySet[pair.Key] = struct{}{}
					}
				case container.Fields[string]:
					for _, pair := range m {
						keySet[pair.Key] = struct{}{}
					}
				}

				if sub.LogProgram != nil {
					notificationLog := notification.FromLogEvent(*logEvent)
					if sub.MatchesLog(notificationLog) {
						totalMatched++
						if len(result.MatchedLogs) < previewMaxLogs {
							// The form renders these with the same v-html log items as the
							// stream, so they need the same escaping. Matching above ran on
							// the raw text.
							search.EscapeHTMLValues(logEvent)
							result.MatchedLogs = append(result.MatchedLogs, *logEvent)
						}
					}
				}
			}
		}

		result.TotalLogs = totalMatched

		if len(keySet) > 0 {
			keys := make([]string, 0, len(keySet))
			for k := range keySet {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			result.MessageKeys = keys
		}
	}

	if sub.TooSlow() {
		errStr := "expression took too long"
		switch {
		case len(result.MatchedContainers) == 0:
			result.ContainerError = &errStr
		case sub.MetricProgram != nil:
			result.MetricError = &errStr
		case sub.EventProgram != nil:
			result.EventError = &errStr
		default:
			result.LogError = &errStr
		}
	}

	writeJSON(w, http.StatusOK, result)
}

func (h *handler) testWebhook(w http.ResponseWriter, r *http.Request) {
	var input TestWebhookInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	templateStr := ""
	if input.Template != nil {
		templateStr = *input.Template
	}

	webhook, err := dispatcher.NewWebhookDispatcher("test", input.URL, templateStr, input.Headers)
	if err != nil {
		errStr := err.Error()
		writeJSON(w, http.StatusOK, &TestWebhookResult{
			Success: false,
			Error:   &errStr,
		})
		return
	}

	mockNotification := testNotification(templateStr)

	unsupported := unsupportedKinds(webhook, mockNotification.Type)

	result := webhook.SendTest(r.Context(), mockNotification)

	var statusCode *int
	if result.StatusCode > 0 {
		statusCode = &result.StatusCode
	}

	var errStr *string
	if result.Error != "" {
		errStr = &result.Error
	}

	writeJSON(w, http.StatusOK, &TestWebhookResult{
		Success:     result.Success,
		StatusCode:  statusCode,
		Error:       errStr,
		Unsupported: unsupported,
	})
}

// unsupportedKinds renders the template for every alert kind but sent, the one the test sends,
// and returns those that fail. One destination serves every kind of alert but a test only sends
// one, so without this a template that only works for log alerts fails silently the first time
// an update or metric alert fires. See #5561.
func unsupportedKinds(webhook *dispatcher.WebhookDispatcher, sent types.NotificationType) []string {
	var kinds []string
	for _, kind := range alertKinds {
		if kind == sent {
			continue
		}
		if _, err := webhook.Render(sampleNotification(kind)); err != nil {
			kinds = append(kinds, string(kind))
		}
	}
	return kinds
}

// readsEvent and readsStat match the field as a whole word, so .Container.State is not .Stat.
var (
	readsEvent = regexp.MustCompile(`\.Event\b`)
	readsStat  = regexp.MustCompile(`\.Stat\b`)
)

// alertKinds is every kind of alert a destination can be sent, in the order they are reported.
var alertKinds = []types.NotificationType{types.LogNotification, types.MetricNotification, types.EventNotification}

// testNotification builds the sample a webhook test sends. A destination is not tied to one
// kind of alert, so the sample follows the template: one that reads .Event or .Stat gets an
// event or metric sample, since a log sample leaves those nil and the template fails to render.
func testNotification(templateStr string) types.Notification {
	switch {
	case readsEvent.MatchString(templateStr):
		return sampleNotification(types.EventNotification)
	case readsStat.MatchString(templateStr):
		return sampleNotification(types.MetricNotification)
	default:
		return sampleNotification(types.LogNotification)
	}
}

// sampleNotification builds a test notification of one kind. Only the matching one of
// .Log, .Stat and .Event is set, as on a real alert.
func sampleNotification(kind types.NotificationType) types.Notification {
	now := time.Now()
	n := types.Notification{
		ID:        "test-notification",
		Timestamp: now,
		Container: types.NotificationContainer{
			ID:       "abc123",
			Name:     "test-container",
			Image:    "nginx:latest",
			State:    "running",
			Health:   "healthy",
			HostID:   "localhost",
			HostName: "localhost",
			Labels:   map[string]string{"env": "test"},
		},
	}

	switch kind {
	case types.EventNotification:
		n.Type = types.EventNotification
		n.Detail = "This is a test event from Dozzle"
		n.Event = &types.NotificationEvent{
			Name:    notification.UpdateAvailableEventName,
			ActorID: "abc123",
			Attributes: map[string]string{
				"image":          "nginx:latest",
				"currentVersion": "1.27.0",
				"latestVersion":  "1.27.1",
				"currentDigest":  "sha256:1111111111111111111111111111111111111111111111111111111111111111",
				"latestDigest":   "sha256:2222222222222222222222222222222222222222222222222222222222222222",
			},
			Timestamp: now,
		}
	case types.MetricNotification:
		n.Type = types.MetricNotification
		n.Detail = "This is a test metric alert from Dozzle"
		n.Stat = &types.NotificationStat{CPUPercent: 85, MemoryPercent: 60, MemoryUsage: 512 * 1024 * 1024}
	default:
		n.Type = types.LogNotification
		n.Detail = "This is a test log message from Dozzle"
		n.Log = &types.NotificationLog{
			ID:        1,
			Message:   "This is a test log message from Dozzle",
			Timestamp: now.UnixMilli(),
			Level:     "info",
			Stream:    "stdout",
			Type:      "simple",
		}
	}
	return n
}

// Releases handler
func (h *handler) releases() *cache.Cache[[]releases.Release] {
	h.releasesOnce.Do(func() {
		h.releasesCache = cache.New(func() ([]releases.Release, error) {
			return releases.Fetch(h.config.Version)
		}, time.Hour)
	})

	return h.releasesCache
}

func (h *handler) getReleases(w http.ResponseWriter, r *http.Request) {
	result, err := h.releases().Get()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// The notes are rendered HTML, around 100 KB, and compress about tenfold.
	w.Header().Set("Content-Type", "application/json")
	writer, done := compressedWriter(w, r)
	defer done()
	if err := json.NewEncoder(writer).Encode(result); err != nil {
		log.Error().Err(err).Msg("error encoding releases")
	}
}
