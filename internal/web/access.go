package web

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sync"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/hostservice"
	"github.com/rs/zerolog"
)

// logUser adds who made the request to a log line. Without login there is
// nobody to name, so the field is left out.
func logUser(r *http.Request) func(*zerolog.Event) {
	return func(e *zerolog.Event) {
		if user := auth.UserFromContext(r.Context()); user != nil {
			e.Str("user", user.Username)
		}
	}
}

func (h *handler) resolveLabels(r *http.Request) container.ContainerLabels {
	labels := h.config.Labels
	if h.config.Authorization.Provider != NONE {
		user := auth.UserFromContext(r.Context())
		if user.ContainerLabels.Exists() {
			labels = user.ContainerLabels
		}
	}
	return labels
}

// restrictedUser reports whether the caller is confined by a per-user label
// filter. The global --filter applies to everyone, so it doesn't count.
func (h *handler) restrictedUser(r *http.Request) bool {
	if h.config.Authorization.Provider == NONE {
		return false
	}
	user := auth.UserFromContext(r.Context())
	return user != nil && user.ContainerLabels.Exists()
}

// actionLabels returns the caller's action_filters, or nil when their actions
// reach every container they can see.
func (h *handler) actionLabels(r *http.Request) container.ContainerLabels {
	if h.config.Authorization.Provider == NONE {
		return nil
	}
	if user := auth.UserFromContext(r.Context()); user != nil && user.ActionLabels.Exists() {
		return user.ActionLabels
	}
	return nil
}

// mayActOn reports whether c, which the caller can already see, is inside their
// action_filters. Matched against the labels the host reported, the same way
// the page decides which buttons to show.
func (h *handler) mayActOn(r *http.Request, c container.Container) bool {
	labels := h.actionLabels(r)
	return !labels.Exists() || container.MatchesLabelFilter(c.Labels, labels)
}

// actionsRestricted reports whether the caller's actions are confined to some
// containers, by their filter or their action_filters. Host and instance wide
// actions refuse them, since those reach past any filter.
func (h *handler) actionsRestricted(r *http.Request) bool {
	return h.restrictedUser(r) || h.actionLabels(r).Exists()
}

// visibleHosts returns the hosts the caller may see. A user with their own filter
// only sees the hosts that run a container they can see.
func (h *handler) visibleHosts(r *http.Request) []container.Host {
	if !h.restrictedUser(r) {
		return h.hostService.Hosts()
	}
	// together, because a hung agent holds each of them for the whole timeout
	var hosts []container.Host
	var wg sync.WaitGroup
	wg.Go(func() { hosts = h.hostService.Hosts() })
	visible := h.visibleHostIDs(r)
	wg.Wait()
	return slices.DeleteFunc(hosts, func(host container.Host) bool { return !visible[host.ID] })
}

// visibleHostIDs is visibleHosts for callers that only need the ids of a
// restricted user's hosts.
func (h *handler) visibleHostIDs(r *http.Request) map[string]bool {
	labels := h.resolveLabels(r)
	containers, errs := h.hostService.ListAllContainers(labels)
	return h.hostsWithContainers(labels, containers, errs)
}

// hostsWithContainers returns the hosts a filter sees containers on, given what
// ListAllContainers answered for it. A host that could not be listed keeps its last
// answer, so a user's own host shows as offline instead of disappearing.
func (h *handler) hostsWithContainers(labels container.ContainerLabels, containers []container.Container, errs []error) map[string]bool {
	hosts := make(map[string]bool)
	for _, c := range containers {
		// a k8s pod that is not scheduled yet has no host
		if c.Host != "" {
			hosts[c.Host] = true
		}
	}

	key := filterKey(labels)
	h.filterHostsMu.Lock()
	defer h.filterHostsMu.Unlock()
	for _, err := range errs {
		if unavailable, ok := errors.AsType[*hostservice.HostUnavailableError](err); ok {
			if h.filterHosts[key][unavailable.Host.ID] {
				hosts[unavailable.Host.ID] = true
			}
		} else if containers == nil {
			// the whole list failed, as k8s does
			maps.Copy(hosts, h.filterHosts[key])
		}
	}
	// a forward proxy can send any filter, so past the cap a new one starts the map
	// over rather than growing it forever (costs a missed offline host, at worst)
	if _, known := h.filterHosts[key]; h.filterHosts == nil || !known && len(h.filterHosts) >= maxFilterHosts {
		h.filterHosts = make(map[string]map[string]bool)
	}
	h.filterHosts[key] = hosts
	return maps.Clone(hosts)
}

const maxFilterHosts = 1000

// rememberHost adds a host that became visible to a filter between two lists.
func (h *handler) rememberHost(labels container.ContainerLabels, id string) {
	h.filterHostsMu.Lock()
	defer h.filterHostsMu.Unlock()
	if hosts := h.filterHosts[filterKey(labels)]; hosts != nil {
		hosts[id] = true
	}
}

// filterKey quotes the values, so two filters never share a key.
func filterKey(labels container.ContainerLabels) string {
	return fmt.Sprintf("%q", labels)
}

// visibleContainerIDs returns the set of container ids the caller may see.
// Used by handlers that receive container ids from the client (or get them
// back from Cloud) and have no other way to run them through the store's ACL.
func (h *handler) visibleContainerIDs(r *http.Request) map[string]struct{} {
	containers, _ := h.hostService.ListAllContainers(h.resolveLabels(r))
	ids := make(map[string]struct{}, len(containers))
	for _, c := range containers {
		ids[c.ID] = struct{}{}
	}
	return ids
}
