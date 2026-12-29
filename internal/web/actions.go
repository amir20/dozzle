package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/amir20/dozzle/internal/analytics"
	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/hostservice"
	"github.com/amir20/dozzle/internal/imagecheck"
	"github.com/amir20/dozzle/internal/updatepolicy"
	"github.com/amir20/dozzle/internal/web/sse"
	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog/log"
)

func (h *handler) findContainerWithActions(w http.ResponseWriter, r *http.Request) (*container.ContainerService, bool) {
	id := chi.URLParam(r, "id")

	if !h.permitActions(r) {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return nil, false
	}

	containerService, err := h.hostService.FindContainer(hostKey(r), id, h.resolveLabels(r))
	if err != nil {
		log.Error().Err(err).Msg("error while trying to find container")
		http.Error(w, err.Error(), http.StatusNotFound)
		return nil, false
	}

	// A container the user can see but that is outside their action_filters
	// takes no actions.
	if !h.mayActOn(r, containerService.Container) {
		log.Warn().Func(logUser(r)).Str("host", containerService.Container.Host).Str("container", containerService.Container.Name).Msg("container is outside the user's action_filters")
		http.Error(w, "your account can't run actions on this container", http.StatusForbidden)
		return nil, false
	}

	return containerService, true
}

// permitActions reports whether the caller holds the actions role. Without
// login everyone does.
func (h *handler) permitActions(r *http.Request) bool {
	if h.config.Authorization.Provider == NONE || auth.UserFromContext(r.Context()).Roles.Has(auth.Actions) {
		return true
	}
	log.Warn().Func(logUser(r)).Msg("user is not permitted to perform actions on container")
	return false
}

// permitUpdate reports whether the caller may replace a container's image,
// which takes the update role on top of actions.
func (h *handler) permitUpdate(r *http.Request) bool {
	if h.config.Authorization.Provider == NONE || auth.UserFromContext(r.Context()).Roles.Has(auth.Actions|auth.Update) {
		return true
	}
	log.Warn().Func(logUser(r)).Msg("user is not permitted to update containers")
	return false
}

// permitCleanup reports whether the caller may prune a host, which takes the
// cleanup role on top of actions.
func (h *handler) permitCleanup(r *http.Request) bool {
	if h.config.Authorization.Provider == NONE || auth.UserFromContext(r.Context()).Roles.Has(auth.Actions|auth.Cleanup) {
		return true
	}
	log.Warn().Func(logUser(r)).Msg("user is not permitted to clean up hosts")
	return false
}

func (h *handler) containerActions(w http.ResponseWriter, r *http.Request) {
	action := chi.URLParam(r, "action")

	containerService, ok := h.findContainerWithActions(w, r)
	if !ok {
		return
	}

	parsedAction, err := container.ParseContainerAction(action)
	if err != nil {
		log.Error().Err(err).Msg("error while trying to parse action")
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if err := containerService.Action(r.Context(), parsedAction); err != nil {
		if errors.Is(err, container.ErrSwarmTask) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if errors.Is(err, errors.ErrUnsupported) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		log.Error().Err(err).Func(logUser(r)).Str("action", action).Str("host", containerService.Container.Host).Str("container", containerService.Container.Name).Msg("error while trying to perform container action")
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	analytics.Count("action." + string(parsedAction))
	log.Info().Func(logUser(r)).Str("action", action).Str("host", containerService.Container.Host).Str("container", containerService.Container.Name).Msg("container action performed")
	http.Error(w, "", http.StatusNoContent)
}

func (h *handler) containerUpdate(w http.ResponseWriter, r *http.Request) {
	if !h.permitUpdate(r) {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	containerService, ok := h.findContainerWithActions(w, r)
	if !ok {
		return
	}
	// A stopped container is never updated. The host refuses one too, but
	// this answers before the progress stream opens.
	if containerService.Container.State != "running" {
		http.Error(w, container.ErrNotRunning.Error(), http.StatusConflict)
		return
	}
	// ContainerService.Update refuses it too, but only once the stream is open.
	if updatepolicy.CheckOnly(containerService.Container.Labels) {
		http.Error(w, container.ErrCheckOnly.Error(), http.StatusForbidden)
		return
	}
	// The body is optional: without a tag the container keeps the one it follows.
	var body struct {
		Tag string `json:"tag"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if body.Tag != "" {
		if _, err := imagecheck.WithTag(containerService.Container.Image, body.Tag); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	analytics.Count("action.update")

	sseWriter, err := sse.NewWriter(r.Context(), w, r)
	if err != nil {
		log.Error().Err(err).Msg("error creating SSE writer")
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer sseWriter.Close()

	// Logged up front so the user is on record however this ends: the swap goes
	// on without the client.
	log.Info().Func(logUser(r)).Str("host", containerService.Container.Host).Str("container", containerService.Container.Name).Str("tag", body.Tag).Msg("container update started")

	progressCh := make(chan container.UpdateProgress, 50)
	errCh := make(chan error, 1)

	go func() {
		_, err := containerService.Update(r.Context(), container.UpdateSourceDozzle, body.Tag, progressCh)
		errCh <- err
	}()

	for progress := range progressCh {
		if err := sseWriter.Event("update-progress", progress); err != nil {
			log.Error().Err(err).Msg("error writing SSE event")
			return
		}
	}

	if err := <-errCh; err != nil {
		log.Error().Err(err).Str("container", containerService.Container.Name).Msg("container update failed")
		return
	}

	log.Info().Str("container", containerService.Container.Name).Msg("container update completed")
}

// workloadRestarter finds a workload only in k8s mode; elsewhere it reports
// hostservice.ErrWorkloadNotFound.
type workloadRestarter interface {
	RolloutRestart(ctx context.Context, namespace, kind, name string, labels, actionLabels container.ContainerLabels) error
}

func (h *handler) rolloutRestart(w http.ResponseWriter, r *http.Request) {
	if !h.permitActions(r) {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}

	restarter, ok := h.hostService.(workloadRestarter)
	if !ok {
		http.Error(w, "rollout restart is only supported in Kubernetes mode", http.StatusNotFound)
		return
	}

	namespace, kind, name := chi.URLParam(r, "namespace"), chi.URLParam(r, "kind"), chi.URLParam(r, "name")
	err := restarter.RolloutRestart(r.Context(), namespace, kind, name, h.resolveLabels(r), h.actionLabels(r))
	switch {
	case errors.Is(err, hostservice.ErrWorkloadNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	case errors.Is(err, errors.ErrUnsupported):
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	case err != nil:
		log.Error().Err(err).Func(logUser(r)).Str("namespace", namespace).Str("kind", kind).Str("name", name).Msg("error while trying to rollout restart")
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	analytics.Count("action.rollout-restart")
	log.Info().Func(logUser(r)).Str("namespace", namespace).Str("kind", kind).Str("name", name).Msg("rollout restart performed")
	http.Error(w, "", http.StatusNoContent)
}

// serviceScaler finds a service only on swarm hosts; elsewhere it reports
// hostservice.ErrServiceNotFound.
type serviceScaler interface {
	ScaleService(ctx context.Context, name string, replicas uint64, labels, actionLabels container.ContainerLabels) error
}

func (h *handler) scaleService(w http.ResponseWriter, r *http.Request) {
	if !h.permitActions(r) {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}

	scaler, ok := h.hostService.(serviceScaler)
	if !ok {
		http.Error(w, "scaling is only supported for swarm services", http.StatusNotFound)
		return
	}

	var body struct {
		Replicas *uint64 `json:"replicas"`
	}
	// At least one: a service scaled to zero has no tasks left, so it drops out
	// of Dozzle along with the control that would scale it back up.
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil || body.Replicas == nil || *body.Replicas < 1 {
		http.Error(w, "replicas must be a number of at least 1", http.StatusBadRequest)
		return
	}

	name := chi.URLParam(r, "name")
	err := scaler.ScaleService(r.Context(), name, *body.Replicas, h.resolveLabels(r), h.actionLabels(r))
	switch {
	case errors.Is(err, hostservice.ErrServiceNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	case errors.Is(err, container.ErrServiceNotReplicated):
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	case errors.Is(err, container.ErrNotSwarmManager):
		http.Error(w, err.Error(), http.StatusConflict)
		return
	case err != nil:
		log.Error().Err(err).Func(logUser(r)).Str("service", name).Uint64("replicas", *body.Replicas).Msg("error while trying to scale service")
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	analytics.Count("action.scale-service")
	log.Info().Func(logUser(r)).Str("service", name).Uint64("replicas", *body.Replicas).Msg("service scaled")
	http.Error(w, "", http.StatusNoContent)
}

// hostPruner reports errors.ErrUnsupported for a host that cannot prune (k8s).
type hostPruner interface {
	PruneHost(ctx context.Context, host string, opts container.PruneOptions) (container.PruneResult, *container.Reclaimable, error)
}

// hostReclaimableLister is implemented by the same host services as hostPruner.
type hostReclaimableLister interface {
	ListReclaimable(ctx context.Context, host string) (container.ReclaimableItems, error)
}

// pruneTimeout bounds a prune detached from its request. Deleting hundreds of
// images can take minutes, and a half-done prune because a tab closed is worse
// than one that finishes unseen.
const pruneTimeout = 10 * time.Minute

type pruneResponse struct {
	SpaceReclaimed uint64                 `json:"spaceReclaimed"`
	Reclaimable    *container.Reclaimable `json:"reclaimable"`
}

func (h *handler) pruneHost(w http.ResponseWriter, r *http.Request) {
	if !h.permitCleanup(r) {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	// A prune reaches stopped containers and volumes outside a label filter, so
	// a user confined to some containers can't run one on the whole host.
	if h.actionsRestricted(r) {
		http.Error(w, "your account only reaches some containers, so it can't clean up the whole host", http.StatusForbidden)
		return
	}

	pruner, ok := h.hostService.(hostPruner)
	if !ok {
		http.Error(w, "this mode has nothing to prune", http.StatusNotFound)
		return
	}

	var opts container.PruneOptions
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&opts); err != nil || !opts.Any() {
		http.Error(w, "pick at least one of images, volumes, containers or buildCache", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), pruneTimeout)
	defer cancel()
	host := hostKey(r)
	result, reclaimable, err := pruner.PruneHost(ctx, host, opts)
	switch {
	case errors.Is(err, hostservice.ErrHostNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	case errors.Is(err, errors.ErrUnsupported):
		http.Error(w, err.Error(), http.StatusNotImplemented)
		return
	case err != nil:
		log.Error().Err(err).Func(logUser(r)).Str("host", host).Interface("prune", opts).Msg("error while pruning host")
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	analytics.Count("action.prune")
	log.Info().Func(logUser(r)).Str("host", host).Interface("prune", opts).Uint64("freed", result.SpaceReclaimed).Msg("host pruned")
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(pruneResponse{SpaceReclaimed: result.SpaceReclaimed, Reclaimable: reclaimable}); err != nil {
		log.Error().Err(err).Msg("error writing prune response")
	}
}

// listReclaimable previews a prune: the images and volumes it would delete now.
// It is gated like pruneHost, since the names describe the whole host.
func (h *handler) listReclaimable(w http.ResponseWriter, r *http.Request) {
	if !h.permitCleanup(r) {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	if h.actionsRestricted(r) {
		http.Error(w, "your account only reaches some containers, so it can't clean up the whole host", http.StatusForbidden)
		return
	}

	lister, ok := h.hostService.(hostReclaimableLister)
	if !ok {
		http.Error(w, "this mode has nothing to prune", http.StatusNotFound)
		return
	}

	host := hostKey(r)
	items, err := lister.ListReclaimable(r.Context(), host)
	switch {
	case errors.Is(err, hostservice.ErrHostNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	case errors.Is(err, errors.ErrUnsupported):
		http.Error(w, err.Error(), http.StatusNotImplemented)
		return
	case err != nil:
		log.Error().Err(err).Str("host", host).Msg("error while listing reclaimable items")
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(items); err != nil {
		log.Error().Err(err).Msg("error writing reclaimable items")
	}
}
