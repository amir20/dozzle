package web

import (
	"net/http"
	"strings"

	"github.com/amir20/dozzle/internal/analytics"
	"github.com/amir20/dozzle/internal/container"
)

// appScope is where an app's copies can be: its own host, or any node.
func appScope(key string) streamScope {
	if container.AppSpansHosts(key) {
		return streamScope{}
	}
	host, _, _ := strings.Cut(key, "/")
	return streamScope{host: host}
}

// streamAppLogs streams every copy of ?app=<key>, and any that starts while it is
// open. That is what carries the page over an update: the stream stays up and the
// new container joins it.
func (h *handler) streamAppLogs(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("app")
	if key == "" {
		http.Error(w, "app is required", http.StatusBadRequest)
		return
	}
	analytics.Count("view.container")

	// Swarm and Kubernetes keep the tasks and pods an update replaced, so stopped
	// ones there are the past, not copies. all=1 asks for them anyway.
	stopped := !container.AppSpansHosts(key) || r.URL.Query().Get("all") == "1"

	h.streamLogsForContainers(w, r, func(c *container.Container) bool {
		if c.State == "created" || (c.State != "running" && c.State != "restarting" && !stopped) {
			return false
		}
		return container.AppKey(*c) == key
	}, appScope(key))
}

// containerApp says which app a container that is gone belonged to, so an old link
// can go there. An app the caller cannot see answers the same as one never known.
func (h *handler) containerApp(w http.ResponseWriter, r *http.Request) {
	id, err := pathParam(r, "id")
	if err != nil {
		http.Error(w, "invalid container", http.StatusBadRequest)
		return
	}
	if key, ok := container.Apps.Find(id); ok {
		visible := h.listStreamContainers(appScope(key), h.resolveLabels(r), func(c *container.Container) bool {
			return container.AppKey(*c) == key
		})
		if len(visible) > 0 {
			writeJSON(w, http.StatusOK, map[string]string{"app": key})
			return
		}
	}
	http.Error(w, "unknown container", http.StatusNotFound)
}
