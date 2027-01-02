package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/amir20/dozzle/internal/cloud"
	"github.com/rs/zerolog/log"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// cloudSearchTimeout caps the round-trip to Doligence Cloud. Search is on
// the keystroke path, but a cold Cloud-side query plus network RTT routinely
// blows past half a second, so 500ms produced spurious timeouts. 3s is still
// short enough that the (debounced) UI stays responsive.
const cloudSearchTimeout = 3 * time.Second

// cloudReadTimeout is for what a page of a log waits on, once, rather than every
// keystroke: stored lines, removed containers and line counts. It leaves room for
// Cloud to be dialed again and to read far back.
const cloudReadTimeout = 10 * time.Second

// browseLimit is the page size, and its cap, for browse mode.
const browseLimit = 200

// maxBrowseContainers is Cloud's own cap on container_ids.
const maxBrowseContainers = 200

// cloudSearchLogs proxies a search query to Doligence Cloud over the existing
// authenticated gRPC connection. Identity is derived server-side from the
// API key — this handler passes neither user nor instance ids.
//
// Status mapping:
//
// With no q but a containerId it browses that container's stored lines instead
// (see SearchLogsRequest in protos/cloud.proto).
//
//	200 — hits returned (may be empty)
//	204 — streamLogs is disabled; nothing to search
//	503 — cloud not configured (no API key) or no SearchLogs func wired
//	504 — cloud round-trip exceeded the search timeout
//	400 — cloud rejected the query itself (InvalidArgument)
//	422 — cloud gave up on a query too broad to finish (ResourceExhausted)
//	502 — any other cloud-side error
func (h *handler) cloudSearchLogs(w http.ResponseWriter, r *http.Request) {
	if h.config.Cloud.SearchLogs == nil {
		writeError(w, http.StatusServiceUnavailable, "cloud not configured")
		return
	}

	cc := h.hostService.CloudConfig()
	if cc == nil || !cc.StreamLogsEnabled() {
		// Defense in depth — the UI already gates on streamLogs, but a stale
		// flag client-side mustn't trigger spurious cloud queries.
		w.WriteHeader(http.StatusNoContent)
		return
	}

	q := r.URL.Query().Get("q")
	hostID := r.URL.Query().Get("hostId")
	containerID := r.URL.Query().Get("containerId")
	// The containers an app ran in, read as one log. Browse mode only.
	var containerIDs []string
	if v := r.URL.Query().Get("containerIds"); v != "" {
		containerIDs = strings.Split(v, ",")
	}
	if len(containerIDs) > maxBrowseContainers {
		writeError(w, http.StatusBadRequest, "too many containers")
		return
	}
	// Browse mode: no query but a container is its stored lines, newest first, or
	// oldest first from `after`. It is how a removed container's logs are read back.
	browse := strings.TrimSpace(q) == "" && (containerID != "" || len(containerIDs) > 0)
	if browse {
		q = ""
	} else if q == "" {
		writeError(w, http.StatusBadRequest, "missing q")
		return
	}
	// Defense in depth: the UI input is short (debounced typing) but a
	// malicious client could POST any size. Reject anything past 512
	// chars rather than fan it out to Cloud's gRPC backend.
	if len(q) > 512 {
		writeError(w, http.StatusBadRequest, "q too long")
		return
	}
	// Cloud caps server-side at 50; mirror it here so a misbehaving client
	// can't tie up the keystroke path with an oversized request. ParseInt
	// with bitSize=32 guarantees the value fits in int32, so the cast is
	// provably safe (out-of-range parses return an error and fall through).
	// Browse mode reads pages of a log rather than matches, so it pages 200 at a time.
	limit, maxLimit := int64(20), int64(50)
	if browse {
		limit, maxLimit = browseLimit, browseLimit
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 32); err == nil && n > 0 {
			limit = min(n, maxLimit)
		}
	}
	// Pagination cursor — pass-through to Cloud. 0 (the default) means
	// "newest"; subsequent pages send back the prior response's nextBefore.
	// `after` is the same for reading onwards from a moment.
	cursor := func(name string) int64 {
		n, err := strconv.ParseInt(r.URL.Query().Get(name), 10, 64)
		if err != nil {
			return 0
		}
		return max(n, 0)
	}

	// The histogram above the results; the page asks for it on its first page only.
	// Cloud counts every container on the instance and the buckets carry no
	// container to filter on, so a label-restricted caller never gets one.
	volume := r.URL.Query().Get("volume") == "1" && !h.restrictedUser(r) && !browse

	// Set by the in-log find handoff. Cloud owns what a find query means.
	regex := r.URL.Query().Get("regex") == "1" && !browse

	timeout := cloudSearchTimeout
	if browse {
		timeout = cloudReadTimeout
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()

	result, err := h.config.Cloud.SearchLogs(ctx, cloud.SearchLogsQuery{
		Query: q, Limit: int32(limit), HostID: hostID, ContainerID: containerID, ContainerIDs: containerIDs,
		Before: cursor("before"), After: cursor("after"), Volume: volume, Regex: regex,
	})
	// A Cloud older than browse mode refuses an empty query. Nothing it stored can be
	// read back then, which the page shows the same way as no lines at all.
	if browse && status.Code(err) == codes.InvalidArgument {
		result, err = &cloud.SearchLogResult{Hits: []cloud.SearchLogHit{}}, nil
	}
	if err != nil {
		if errors.Is(err, cloud.ErrNotConfigured) {
			writeError(w, http.StatusServiceUnavailable, "cloud not configured")
			return
		}
		// A blown deadline can surface two ways: as context.DeadlineExceeded
		// when our own ctx fires first, or as a gRPC status with code
		// DeadlineExceeded when the server-side deadline trips. status.Code
		// walks the %w wrap chain, so both map to a 504.
		if errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded {
			log.Warn().Dur("after", timeout).Bool("browse", browse).Msg("cloud search timed out")
			writeError(w, http.StatusGatewayTimeout, "cloud search timed out")
			return
		}
		// Cloud words these two for the person who typed the query ("wrap it
		// in double quotes…"), so pass the message through. Every other code
		// stays generic: its message describes Cloud's internals, not the
		// search. Unwrapped with AsType rather than status.Convert: the client
		// wraps the status ("cloud: search: %w"), and Convert would report the
		// whole wrapped string as the message.
		if grpcErr, ok := errors.AsType[grpcStatusError](err); ok {
			switch st := grpcErr.GRPCStatus(); st.Code() {
			case codes.InvalidArgument:
				writeError(w, http.StatusBadRequest, st.Message())
				return
			case codes.ResourceExhausted:
				writeError(w, http.StatusUnprocessableEntity, st.Message())
				return
			}
		}
		log.Warn().Err(err).Msg("cloud search failed")
		writeError(w, http.StatusBadGateway, "cloud search failed")
		return
	}

	// Cloud scopes hits to the instance, not to the user. A label-restricted
	// caller must not see lines from containers outside their scope, so drop
	// anything the store wouldn't hand them, and the instance-wide counts too. Fails closed: a container Cloud
	// still has logs for but the store no longer knows about is dropped too.
	if h.restrictedUser(r) && result != nil {
		visible := h.visibleContainerIDs(r)
		hits := make([]cloud.SearchLogHit, 0, len(result.Hits))
		for _, hit := range result.Hits {
			if _, ok := visible[hit.ContainerID]; ok {
				hits = append(hits, hit)
			}
		}
		result.Hits = hits
		result.Volume, result.StepNs, result.Total = nil, 0, nil
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

// grpcStatusError is an error carrying a gRPC status. It embeds error because
// errors.AsType requires its type argument to implement it.
type grpcStatusError interface {
	error
	GRPCStatus() *status.Status
}
