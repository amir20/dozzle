package web

import (
	"encoding/json"
	"net/http"
)

func (h *handler) debugStore(w http.ResponseWriter, r *http.Request) {
	respone := make(map[string]any)
	respone["hosts"] = h.visibleHosts(r)
	containers, errors := h.hostService.ListAllContainers(h.resolveLabels(r))
	respone["containers"] = containers
	// an error carries the host it is about
	if !h.restrictedUser(r) {
		respone["errors"] = errors
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(respone)
}
