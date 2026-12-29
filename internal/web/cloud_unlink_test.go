package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/amir20/dozzle/internal/notification"
	"github.com/amir20/dozzle/internal/notification/dispatcher"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type cloudUnlinkRecorder struct {
	HostService
	cc *notification.CloudConfig
}

func (s *cloudUnlinkRecorder) CloudConfig() *notification.CloudConfig { return s.cc }
func (s *cloudUnlinkRecorder) RemoveCloudConfig()                     { s.cc = nil }

// Unlinking asks Cloud to delete the key, but nothing Cloud answers may leave
// this Dozzle linked.
func Test_deleteCloudConfig_deletes_key_and_always_unlinks(t *testing.T) {
	const unreachable = 0
	for name, status := range map[string]int{
		"deleted":             http.StatusNoContent,
		"already gone":        http.StatusUnauthorized,
		"older cloud":         http.StatusNotFound,
		"used by another":     http.StatusConflict,
		"cloud error":         http.StatusInternalServerError,
		"cloud not reachable": unreachable,
	} {
		t.Run(name, func(t *testing.T) {
			h := restrictedHandler(t)
			rec := &cloudUnlinkRecorder{HostService: h.hostService, cc: &notification.CloudConfig{APIKey: "cloud-key"}}
			h.hostService = rec

			var calls []*http.Request
			cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.NotNil(t, rec.cc, "the key must be deleted before the local config")
				calls = append(calls, r)
				w.WriteHeader(status)
			}))
			defer cloud.Close()
			if status == unreachable {
				cloud.Close()
			}
			t.Setenv("DOLIGENCE_URL", cloud.URL)

			updates := 0
			h.config.Cloud = CloudHooks{
				OnUpdate: func() { updates++ },
				Identity: func() map[string]string {
					return map[string]string{"x-instance-id": "host", "x-dozzle-mode": "server", "x-dozzle-install-id": "install"}
				},
			}

			rr := httptest.NewRecorder()
			h.deleteCloudConfig(rr, httptest.NewRequest(http.MethodDelete, "/api/cloud/config", nil))

			assert.Equal(t, http.StatusNoContent, rr.Code)
			assert.Nil(t, rec.cc)
			assert.Equal(t, 1, updates)
			if status == unreachable {
				return
			}
			require.Len(t, calls, 1)
			assert.Equal(t, http.MethodDelete, calls[0].Method)
			assert.Equal(t, "/api/key", calls[0].URL.Path)
			assert.Equal(t, "cloud-key", calls[0].Header.Get("X-API-Key"))
			assert.Equal(t, "host", calls[0].Header.Get("X-Instance-Id"))
			assert.Equal(t, "server", calls[0].Header.Get("X-Dozzle-Mode"))
			assert.Equal(t, "install", calls[0].Header.Get("X-Dozzle-Install-Id"))
			assert.NotContains(t, calls[0].Header, "X-Dozzle-Swarm-Cluster-Id")
			assert.Equal(t, dispatcher.UserAgent, calls[0].UserAgent())
		})
	}
}
