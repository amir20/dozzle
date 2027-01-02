package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/amir20/dozzle/internal/cloud"
	"github.com/amir20/dozzle/internal/container"
	"github.com/rs/zerolog/log"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// removedPageLimit is the default page, and its cap, for cloudRemoved: Cloud's own cap.
const removedPageLimit = 50

// cloudRemoved lists the containers Cloud remembers that are no longer here, one
// page at a time, newest first: by exact name for a container's title menu, by a
// part of one for search, or every one for the sidebar. Cloud decides how far
// back that goes (its plan's log retention), so Dozzle never holds more than its
// own day in memory.
//
// Removed containers name only their group, not the labels a per-user filter
// checks, so a label-restricted user gets none, as on the events stream.
//
//	200 — a page (may be empty, and is when streaming is off or Cloud is older)
//	503 — cloud not configured
//	504 — cloud round-trip exceeded the timeout
//	502 — any other cloud-side error
func (h *handler) cloudRemoved(w http.ResponseWriter, r *http.Request) {
	if h.config.Cloud.ListRemoved == nil {
		writeError(w, http.StatusServiceUnavailable, "cloud not configured")
		return
	}
	empty := cloud.RemovedPage{Containers: []container.RemovedContainer{}}
	// Without streamed logs a removed container has nothing to open.
	if cc := h.hostService.CloudConfig(); cc == nil || !cc.StreamLogsEnabled() || h.restrictedUser(r) {
		writeJSON(w, http.StatusOK, empty)
		return
	}

	q := r.URL.Query()
	query := cloud.RemovedQuery{Name: q.Get("name"), Query: q.Get("q"), Limit: removedPageLimit}
	if len(query.Name) > 512 || len(query.Query) > 512 {
		writeError(w, http.StatusBadRequest, "name too long")
		return
	}
	if n, err := strconv.ParseInt(q.Get("limit"), 10, 32); err == nil && n > 0 {
		query.Limit = int32(min(n, removedPageLimit))
	}
	if n, err := strconv.ParseInt(q.Get("before"), 10, 64); err == nil && n > 0 {
		query.Before = n
	}
	live, _ := h.hostService.ListAllContainers(nil)
	for _, c := range live {
		query.Exclude = append(query.Exclude, c.ID)
	}

	ctx, cancel := context.WithTimeout(r.Context(), cloudReadTimeout)
	defer cancel()
	page, err := h.config.Cloud.ListRemoved(ctx, query)
	if err != nil {
		switch {
		case errors.Is(err, cloud.ErrNotConfigured):
			writeError(w, http.StatusServiceUnavailable, "cloud not configured")
		case errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded:
			log.Warn().Dur("after", cloudReadTimeout).Msg("cloud removed containers timed out")
			writeError(w, http.StatusGatewayTimeout, "cloud removed containers timed out")
		case status.Code(err) == codes.Unimplemented:
			writeJSON(w, http.StatusOK, empty)
		default:
			log.Warn().Err(err).Msg("cloud removed containers failed")
			writeError(w, http.StatusBadGateway, "cloud removed containers failed")
		}
		return
	}
	// An older Cloud ignores the paged fields and answers with its whole log-backed
	// list: no window says so. That list has no paging, so it is not passed on.
	if page.WindowNs == 0 {
		writeJSON(w, http.StatusOK, empty)
		return
	}
	// Cloud already left out what was excluded; History drops one a host relisted
	// since, and marks what a running container of the same workload took over.
	page.Containers = container.History(page.Containers, live)
	writeJSON(w, http.StatusOK, page)
}
