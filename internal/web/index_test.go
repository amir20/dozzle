package web

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/container/docker"
	"github.com/amir20/dozzle/internal/hostservice"
	"github.com/amir20/dozzle/internal/notification"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestEntryAssets(t *testing.T) {
	var manifest map[string]any
	err := json.Unmarshal([]byte(`{
		"assets/main.ts": {
			"file": "assets/main-abc.js",
			"css": ["assets/main-abc.css"],
			"imports": ["_ContainerIcon-def.js", "_shared-ghi.js"],
			"dynamicImports": ["assets/pages/index.vue"]
		},
		"_ContainerIcon-def.js": {
			"file": "assets/ContainerIcon-def.js",
			"css": ["assets/ContainerIcon-def.css"],
			"imports": ["_shared-ghi.js"]
		},
		"_shared-ghi.js": {
			"file": "assets/shared-ghi.js",
			"css": ["assets/shared-ghi.css"]
		},
		"assets/pages/index.vue": {
			"file": "assets/index-jkl.js",
			"css": ["assets/pages-jkl.css"]
		}
	}`), &manifest)
	assert.NoError(t, err)

	entry, styles, preloads := entryAssets(manifest, "assets/main.ts")

	assert.Equal(t, "assets/main-abc.js", entry)
	// Statically imported chunks first, entry's own stylesheet last. Lazy page CSS is left
	// to the preload helper.
	assert.Equal(t, []string{"assets/shared-ghi.css", "assets/ContainerIcon-def.css", "assets/main-abc.css"}, styles)
	// Every statically imported chunk gets a modulepreload hint. The entry is excluded,
	// since the <script> tag already requests it, as are lazy pages.
	assert.Equal(t, []string{"assets/ContainerIcon-def.js", "assets/shared-ghi.js"}, preloads)
}

func TestEntryAssetsMissingEntry(t *testing.T) {
	entry, styles, preloads := entryAssets(map[string]any{}, "assets/main.ts")

	assert.Empty(t, entry)
	assert.Empty(t, styles)
	assert.Empty(t, preloads)
}

func Test_index_preloads_the_files_of_the_page_it_opens(t *testing.T) {
	const manifest = `{
		"assets/main.ts": {"file": "main.js", "css": ["main.css"], "imports": ["_shared.js"]},
		"_shared.js": {"file": "shared.js", "css": ["shared.css"]},
		"_table.js": {"file": "table.js", "css": ["table.css"], "imports": ["_shared.js"]},
		"_log.js": {"file": "log.js", "imports": ["assets/main.ts"]},
		"assets/pages/index.vue": {"file": "home.js", "css": ["home.css"], "imports": ["_shared.js", "_table.js"]},
		"assets/pages/app/[...path].vue": {"file": "app.js", "imports": ["_log.js"]},
		"assets/pages/login.vue": {"file": "login.js"}
	}`
	h := twoHostsHandler(&twoHosts{}, Config{})
	h.content = fstest.MapFS{
		".vite/manifest.json": {Data: []byte(manifest)},
		"index.html":          {Data: []byte(`{{ range .Styles }}{{ . }} {{ end }}| {{ range .Preload }}{{ . }} {{ end }}| {{ .Entry }}`)},
	}

	for path, want := range map[string]string{
		"/":                    "shared.css main.css table.css home.css | shared.js table.js home.js | main.js",
		"/app/local/shop/web":  "shared.css main.css | shared.js log.js app.js | main.js",
		"/settings":            "shared.css main.css | shared.js | main.js",
		"/login?redirectUrl=/": "shared.css main.css | shared.js | main.js",
	} {
		h.config.Authorization.Provider = NONE
		rr := httptest.NewRecorder()
		createRouter(h).ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, want, rr.Body.String(), path)
	}
}

// The page decides whether to ask for the cloud status and the recent-alerts
// history at all from `linked`, so fetching it put a round trip in front of both.
// The server knows it at render time; this pins that the shell says so.
func Test_index_inlines_cloud_config(t *testing.T) {
	render := func(t *testing.T, cc *notification.CloudConfig, host string) (map[string]any, string) {
		t.Helper()

		// The same script context the real shell uses: html/template escapes for the
		// context it is in, so the config only survives as JSON inside this tag.
		const tmpl = `<script type="application/json" id="config__json">{{ marshal .Config }}</script>`
		memfs := fstest.MapFS{"index.html": {Data: []byte(tmpl)}}

		client := new(MockedClient)
		client.On("ListContainers", mock.Anything, mock.Anything).Return([]container.Container{}, nil)
		client.On("Host").Return(container.Host{ID: "localhost"})
		client.On("ContainerEvents", mock.Anything, mock.AnythingOfType("chan<- container.ContainerEvent")).Return(nil)

		manager := hostservice.NewRetriableClientManager(nil, nil, 3*time.Second, tls.Certificate{}, docker.NewService(client, container.ContainerLabels{}))
		h := &handler{
			hostService: &cloudLinkedService{HostService: hostservice.NewMultiHostService(manager, 3*time.Second), cc: cc},
			content:     memfs,
			config:      &Config{Base: "/", Authorization: Authorization{Provider: NONE}},
		}

		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Host = host
		createRouter(h).ServeHTTP(rr, req)
		require.Equal(t, http.StatusOK, rr.Code)

		body := rr.Body.String()
		_, inner, ok := strings.Cut(body, `id="config__json">`)
		require.True(t, ok, "shell did not render the config script tag: %s", body)
		inner, _, ok = strings.Cut(inner, "</script>")
		require.True(t, ok)

		var config map[string]any
		require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(inner)), &config))
		return config, body
	}

	t.Run("linked instance ships what /api/cloud/config would answer", func(t *testing.T) {
		config, body := render(t, &notification.CloudConfig{APIKey: "super-secret-key", Prefix: "acme"}, "localhost")

		assert.Equal(t, map[string]any{"prefix": "acme", "linked": true, "streamLogs": true}, config["cloudConfig"])
		// Knowing the instance is linked does not need the key that does the
		// linking, and this one rides along in HTML to every signed-in reader.
		assert.NotContains(t, body, "super-secret-key")
	})

	t.Run("unlinked instance says so rather than staying quiet", func(t *testing.T) {
		config, _ := render(t, nil, "localhost")

		// Present and null, not absent: the page seeds from this key, and an absent
		// one is indistinguishable from an older shell that never carried it.
		require.Contains(t, config, "cloudConfig")
		assert.Nil(t, config["cloudConfig"])
	})

	// The UI hides the shell from this, so it must follow the request's Host the
	// same way shellHostAllowed does.
	t.Run("shellHostAllowed follows the request host", func(t *testing.T) {
		config, _ := render(t, nil, "dozzle.tail1234.ts.net")
		assert.Equal(t, true, config["shellHostAllowed"])

		config, _ = render(t, nil, "logs.example.com")
		assert.Equal(t, false, config["shellHostAllowed"])
	})

	// Without login nobody holds roles, so the clean up gate must follow
	// enableActions here, or the UI hides a prune the server would allow.
	t.Run("enableCleanup is set without login", func(t *testing.T) {
		config, _ := render(t, nil, "localhost")
		require.Contains(t, config, "enableCleanup")
		assert.Equal(t, config["enableActions"], config["enableCleanup"])
	})
}
