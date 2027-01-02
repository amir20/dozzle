package web

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/amir20/dozzle/internal/cloud"
	"github.com/amir20/dozzle/internal/container"
	"github.com/rs/zerolog/log"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Half an hour each, which is about as fine as a table cell can show a day.
const (
	memoryHistoryWindow  = 24 * time.Hour
	memoryHistoryBuckets = 48
)

type memoryHistory struct {
	Since  int64 `json:"since"`
	Bucket int64 `json:"bucket"`
	// By host/id, as the browser knows a container.
	Containers map[string][]int64 `json:"containers"`
}

// cloudMemoryHistory answers with a day of memory for every container the caller
// may see, for the line beside each app on the home page. Cloud answers for the
// whole instance by name; matching those to the caller's own list of containers
// is also what keeps a filtered user to theirs.
//
//	200 — the lines (none when Cloud has none, or does not serve the RPC)
//	503 — cloud not configured
//	504 — cloud round-trip exceeded the timeout
//	502 — any other cloud-side error
func (h *handler) cloudMemoryHistory(w http.ResponseWriter, r *http.Request) {
	if h.config.Cloud.GetMemoryHistory == nil {
		writeError(w, http.StatusServiceUnavailable, "cloud not configured")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), cloudAlertsTimeout)
	defer cancel()

	until := time.Now()
	history, err := h.config.Cloud.GetMemoryHistory(ctx, until.Add(-memoryHistoryWindow).UnixNano(), until.UnixNano(), memoryHistoryBuckets)
	if err != nil {
		switch {
		case errors.Is(err, cloud.ErrNotConfigured):
			writeError(w, http.StatusServiceUnavailable, "cloud not configured")
		case errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded:
			writeError(w, http.StatusGatewayTimeout, "cloud memory history timed out")
		case status.Code(err) == codes.Unimplemented:
			writeJSON(w, http.StatusOK, memoryHistory{Containers: map[string][]int64{}})
		default:
			log.Warn().Err(err).Msg("cloud memory history failed")
			writeError(w, http.StatusBadGateway, "cloud memory history failed")
		}
		return
	}

	// A host that is down is left out, like it is from the table.
	containers, _ := h.hostService.ListAllContainers(h.resolveLabels(r))
	result := memoryHistory{Since: history.Since, Bucket: history.Bucket, Containers: make(map[string][]int64, len(containers))}
	restricted := h.restrictedUser(r)
	// Every task Swarm ran in a slot has the slot's name. The series goes to the one
	// that runs, or ran last, as an app adds up what its containers have.
	slices.SortStableFunc(containers, func(a, b container.Container) int {
		if up := a.State == "running"; up != (b.State == "running") {
			if up {
				return -1
			}
			return 1
		}
		return b.Created.Compare(a.Created)
	})
	taken := map[cloud.MemorySeriesKey]bool{}
	for _, c := range containers {
		key := cloud.MemorySeriesKey{Host: c.Host, Name: container.StoredName(c.Name)}
		usage, ok := history.Series[key]
		if !ok || (taken[key] && c.State != "running") {
			continue
		}
		taken[key] = true
		// Whatever ran under this name before may have been one a filtered user
		// could not see, so theirs starts with the container itself.
		if restricted {
			usage = slices.Clone(usage)
			for i := range usage {
				if history.Since+int64(i)*history.Bucket < c.Created.UnixMilli() {
					usage[i] = -1
				}
			}
		}
		result.Containers[c.Host+"/"+c.ID] = usage
	}
	writeJSON(w, http.StatusOK, result)
}
