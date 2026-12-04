package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/amir20/dozzle/internal/cloud"
	"github.com/amir20/dozzle/internal/container"
	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog/log"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// cloudContainerMetrics reads back what Cloud kept for one container.
//
// The container is resolved through the caller's own scope first, so a filtered
// user cannot read the history of a container they cannot see. Cloud has never
// heard of a Dozzle user and would happily answer for any container on the
// instance.
//
//	200 — points returned (may be empty)
//	404 — no such container, or not one this caller may see
//	503 — cloud not configured
//	504 — cloud round-trip exceeded the timeout
//	502 — any other cloud-side error
func (h *handler) cloudContainerMetrics(w http.ResponseWriter, r *http.Request) {
	if h.config.Cloud.GetContainerMetrics == nil {
		writeError(w, http.StatusServiceUnavailable, "cloud not configured")
		return
	}

	// Resolved through the caller's own scope rather than passed through: cloud
	// has never heard of a Dozzle user and would answer for any container on the
	// instance. A container this caller cannot see reads as one that does not
	// exist. The lookup is also where the name comes from, which is what cloud
	// keys these samples by.
	name, host, until, ok := h.metricsTarget(r)
	if !ok {
		writeError(w, http.StatusNotFound, "container not found")
		return
	}

	window, buckets := metricsWindow(r)

	ctx, cancel := context.WithTimeout(r.Context(), cloudAlertsTimeout)
	defer cancel()

	result, err := h.config.Cloud.GetContainerMetrics(ctx, name, host, until.Add(-window).UnixNano(), until.UnixNano(), buckets)
	if err != nil {
		if errors.Is(err, cloud.ErrNotConfigured) {
			writeError(w, http.StatusServiceUnavailable, "cloud not configured")
			return
		}
		if errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded {
			writeError(w, http.StatusGatewayTimeout, "cloud metrics timed out")
			return
		}
		// Cloud may not serve this RPC yet. That is an empty chart with a line
		// saying so, not an error banner.
		if status.Code(err) == codes.Unimplemented {
			writeMetrics(w, &cloud.MetricResult{Points: []cloud.MetricPoint{}})
			return
		}
		log.Warn().Err(err).Msg("cloud container metrics failed")
		writeError(w, http.StatusBadGateway, "cloud metrics failed")
		return
	}

	writeMetrics(w, result)
}

// metricsTarget is the name and host Cloud keys a container's samples by, and the end
// of its history: now for a running container, when it stopped for a stopped or lately
// removed one. A
// removed record carries no labels to filter on, so a label-restricted user only
// ever gets live ones, as the events stream withholds the records from them.
func (h *handler) metricsTarget(r *http.Request) (name, host string, until time.Time, ok bool) {
	id := chi.URLParam(r, "id")
	if service, err := h.hostService.FindContainer(hostKey(r), id, h.resolveLabels(r)); err == nil {
		c := service.Container
		// A stopped container's history ends when it stopped, so a short window is the
		// run-up to the exit rather than the quiet minutes since.
		if (c.State == "exited" || c.State == "dead") && !c.FinishedAt.IsZero() {
			return c.Name, c.Host, c.FinishedAt, true
		}
		return c.Name, c.Host, time.Now(), true
	}
	if h.restrictedUser(r) {
		return "", "", time.Time{}, false
	}
	removed, found := container.Removed.Find(hostKey(r), id)
	if !found {
		return "", "", time.Time{}, false
	}
	// Its history ends when it stopped; the minutes it sat stopped before removal hold nothing.
	end := removed.RemovedAt
	if !removed.FinishedAt.IsZero() && removed.FinishedAt.Before(end) {
		end = removed.FinishedAt
	}
	return removed.RunName(), removed.Host, end, true
}

// cloudHostMetrics reads back what Cloud kept for every host on the instance,
// summed across each host's containers.
//
// Open to a filtered user too, for the hosts they can see. A host's sum takes in
// containers they cannot see, but only as a total: the top-container lists, the
// one place names come back, are dropped for them.
//
//	200 — hosts returned (may be empty)
//	503 — cloud not configured
//	504 — cloud round-trip exceeded the timeout
//	502 — any other cloud-side error
func (h *handler) cloudHostMetrics(w http.ResponseWriter, r *http.Request) {
	if h.config.Cloud.GetHostMetrics == nil {
		writeError(w, http.StatusServiceUnavailable, "cloud not configured")
		return
	}

	window, buckets := metricsWindow(r)
	until := time.Now()
	query := cloud.HostMetricsQuery{
		SinceNs: until.Add(-window).UnixNano(),
		UntilNs: until.UnixNano(),
		Buckets: buckets,
		Top:     hostTopMetric(r.URL.Query().Get("top")),
		TopOnly: r.URL.Query().Get("topOnly") == "1",
	}
	// The lists name containers, so a filtered reader is never asked about them,
	// and a request for nothing but a list has nothing left to ask Cloud.
	restricted := h.restrictedUser(r)
	if restricted {
		if query.TopOnly {
			writeHostMetrics(w, &cloud.HostMetricResult{})
			return
		}
		query.Top = ""
	}

	ctx, cancel := context.WithTimeout(r.Context(), cloudAlertsTimeout)
	defer cancel()

	result, err := h.config.Cloud.GetHostMetrics(ctx, query)
	if err != nil {
		if errors.Is(err, cloud.ErrNotConfigured) {
			writeError(w, http.StatusServiceUnavailable, "cloud not configured")
			return
		}
		if errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded {
			writeError(w, http.StatusGatewayTimeout, "cloud metrics timed out")
			return
		}
		// An older Cloud has no host sums. That reads as nothing recorded.
		if status.Code(err) == codes.Unimplemented {
			result = &cloud.HostMetricResult{}
		} else {
			log.Warn().Err(err).Msg("cloud host metrics failed")
			writeError(w, http.StatusBadGateway, "cloud metrics failed")
			return
		}
	}
	if restricted {
		visible := h.visibleHostIDs(r)
		result.Hosts = slices.DeleteFunc(result.Hosts, func(host cloud.HostMetrics) bool { return !visible[host.HostID] })
		for i := range result.Hosts {
			result.Hosts[i].Top = nil
		}
	}
	writeHostMetrics(w, result)
}

// hostTopMetric passes on only the lists Cloud knows; anything else asks for none.
func hostTopMetric(v string) string {
	switch v {
	case "cpu", "memory", "network", "disk":
		return v
	}
	return ""
}

func writeHostMetrics(w http.ResponseWriter, result *cloud.HostMetricResult) {
	if result.Hosts == nil {
		result.Hosts = []cloud.HostMetrics{}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Error().Err(err).Msg("failed to encode cloud host metrics")
	}
}

// metricsWindow reads the window and bucket count the metrics panel asks for.
// A window rather than a start: "the last hour" is the question, and the panel
// is the only caller.
func metricsWindow(r *http.Request) (time.Duration, int32) {
	q := r.URL.Query()
	window := time.Hour
	if v := q.Get("window"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 && d <= 7*24*time.Hour {
			window = d
		}
	}

	buckets := int32(120)
	if v := q.Get("buckets"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 32); err == nil && n > 0 && n <= 1000 {
			buckets = int32(n)
		}
	}
	return window, buckets
}

func writeMetrics(w http.ResponseWriter, result *cloud.MetricResult) {
	if result == nil {
		result = &cloud.MetricResult{Points: []cloud.MetricPoint{}}
	}
	if result.Points == nil {
		result.Points = []cloud.MetricPoint{}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Error().Err(err).Msg("failed to encode cloud metrics")
	}
}
