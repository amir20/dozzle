package web

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/amir20/dozzle/internal/cloud"
	"github.com/rs/zerolog/log"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// logVolumeMaxContainers is Cloud's own cap on one count.
const logVolumeMaxContainers = 200

// cloudLogVolume counts the lines Cloud stored for the containers in `ids`, for
// the strip above an app's log. A label-restricted user gets the ones they can
// see: a removed container names no labels to check, so none of those.
//
//	200 — the counts (empty when streaming is off, Cloud has none, or it is older)
//	400 — too many containers
//	503 — cloud not configured
//	504 — cloud round-trip exceeded the timeout
//	502 — any other cloud-side error
func (h *handler) cloudLogVolume(w http.ResponseWriter, r *http.Request) {
	if h.config.Cloud.GetLogVolume == nil {
		writeError(w, http.StatusServiceUnavailable, "cloud not configured")
		return
	}
	ids := strings.FieldsFunc(r.URL.Query().Get("ids"), func(c rune) bool { return c == ',' })
	if len(ids) > logVolumeMaxContainers {
		writeError(w, http.StatusBadRequest, "too many containers")
		return
	}
	if h.restrictedUser(r) {
		visible := h.visibleContainerIDs(r)
		allowed := ids[:0]
		for _, id := range ids {
			if _, ok := visible[id]; ok {
				allowed = append(allowed, id)
			}
		}
		ids = allowed
	}
	empty := cloud.LogVolume{Volume: []cloud.SearchVolumeBucket{}, Containers: []cloud.LogVolumeContainer{}}
	if cc := h.hostService.CloudConfig(); cc == nil || !cc.StreamLogsEnabled() || len(ids) == 0 {
		writeJSON(w, http.StatusOK, empty)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), cloudReadTimeout)
	defer cancel()
	volume, err := h.config.Cloud.GetLogVolume(ctx, ids)
	if err != nil {
		switch {
		case errors.Is(err, cloud.ErrNotConfigured):
			writeError(w, http.StatusServiceUnavailable, "cloud not configured")
		case errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded:
			log.Warn().Dur("after", cloudReadTimeout).Msg("cloud log volume timed out")
			writeError(w, http.StatusGatewayTimeout, "cloud log volume timed out")
		case status.Code(err) == codes.Unimplemented:
			writeJSON(w, http.StatusOK, empty)
		default:
			log.Warn().Err(err).Msg("cloud log volume failed")
			writeError(w, http.StatusBadGateway, "cloud log volume failed")
		}
		return
	}
	writeJSON(w, http.StatusOK, volume)
}
