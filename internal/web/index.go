package web

import (
	"bytes"
	"compress/gzip"
	"html/template"
	"io"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"encoding/json"

	"net/http"
	"net/url"
	"os"
	"path"
	"slices"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/profile"
	"github.com/andybalholm/brotli"
	"github.com/rs/zerolog/log"
)

func (h *handler) index(w http.ResponseWriter, req *http.Request) {
	if path := req.URL.Path; path != "" && path != "/" && h.serveAsset(w, req, path) {
		return
	}
	// Never the page: it answers 200 with the signed-in user's config, and the service
	// worker keeps whatever a hashed asset URL returns.
	if strings.HasPrefix(req.URL.Path, "assets/") {
		http.NotFound(w, req)
		return
	}
	h.executeTemplate(w, req)
}

// serveAsset serves a built asset, reporting whether it handled the request; anything
// unknown falls through to the SPA template. Text assets exist only as the `.br`
// sibling written by scripts/compress-dist.js, so they are served as-is to a client that
// accepts brotli, re-encoded as gzip for one that only takes that, and inflated otherwise.
func (h *handler) serveAsset(w http.ResponseWriter, req *http.Request, name string) bool {
	if file, err := h.content.Open(name); err == nil {
		file.Close()
		w.Header().Set("Cache-Control", cacheControlFor(name))
		fileServer.ServeHTTP(w, req)
		return true
	}

	file, err := h.content.Open(name + ".br")
	if err != nil {
		return false
	}
	defer file.Close()

	w.Header().Set("Cache-Control", cacheControlFor(name))
	w.Header().Set("Content-Type", contentTypeFor(name))
	w.Header().Add("Vary", "Accept-Encoding")

	if acceptsBrotli(req) {
		w.Header().Set("Content-Encoding", "br")
		if stat, err := file.Stat(); err == nil {
			w.Header().Set("Content-Length", strconv.FormatInt(stat.Size(), 10))
		}
		io.Copy(w, file)
		return true
	}

	if acceptsGzip(req) {
		w.Header().Set("Content-Encoding", "gzip")
		if gz, ok := gzipped(name, file); ok {
			w.Header().Set("Content-Length", strconv.Itoa(len(gz)))
			w.Write(gz)
			return true
		}
		gw := gzip.NewWriter(w)
		defer gw.Close()
		io.Copy(gw, brotli.NewReader(file))
		return true
	}

	io.Copy(w, brotli.NewReader(file))
	return true
}

// Chrome and Firefox only offer brotli over HTTPS, so anyone opening Dozzle at
// http://<lan-ip> asks for gzip. Inflating to identity sent every chunk at full size,
// several times what br would be. Each asset is re-encoded once on first request and
// kept, since the set is fixed for the life of the binary. Anything whose `.br` is
// bigger than maxCachedGzip (the duckdb wasm) is gzipped on the fly instead of held.
const maxCachedGzip = 1 << 20

var gzipCache sync.Map // asset name -> []byte

func gzipped(name string, file fs.File) ([]byte, bool) {
	if cached, ok := gzipCache.Load(name); ok {
		return cached.([]byte), true
	}
	if stat, err := file.Stat(); err != nil || stat.Size() > maxCachedGzip {
		return nil, false
	}

	var buf bytes.Buffer
	gw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err := io.Copy(gw, brotli.NewReader(file)); err != nil {
		return nil, false
	}
	if err := gw.Close(); err != nil {
		return nil, false
	}
	cached, _ := gzipCache.LoadOrStore(name, buf.Bytes())
	return cached.([]byte), true
}

func (h *handler) executeTemplate(w http.ResponseWriter, req *http.Request) {
	base := ""
	if h.config.Base != "/" {
		base = h.config.Base
	}

	// The shell carries the session's config as inline JSON and names this build's
	// hashed chunks, so it can never be reused. It had no cache headers at all,
	// and a response with no Cache-Control, no ETag and no Last-Modified is one a
	// browser may hold under heuristic freshness. An iOS home screen app relaunching
	// days later then re-rendered a shell that still claimed a signed-in user and
	// pointed at chunks the last upgrade deleted: nothing mounts, and standalone
	// mode has no error page to say why. Set before the login redirect too, so that
	// is not what gets held instead.
	w.Header().Set("Cache-Control", "no-store")

	// The MCP consent page is one click from handing a client a token, so it
	// must not load inside someone else's frame. The rest of the app stays
	// embeddable, which people rely on.
	// vue-router matches case-insensitively and with a trailing slash, so the
	// check covers every spelling that renders the page.
	if strings.HasPrefix(strings.ToLower(strings.TrimPrefix(req.URL.Path, "/")), "mcp/") {
		w.Header().Set("X-Frame-Options", "DENY")
		if csp := w.Header().Get("Content-Security-Policy"); csp != "" {
			w.Header().Set("Content-Security-Policy", csp+" frame-ancestors 'none';")
		} else {
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'none';")
		}
	}

	user := auth.UserFromContext(req.Context())

	// Handle unauthorized cases early
	if user == nil {
		switch h.config.Authorization.Provider {
		case FORWARD_PROXY:
			log.Error().Msg("Unable to find remote user. Please check your proxy configuration. Expecting headers Remote-Email, Remote-User, Remote-Name.")
			log.Debug().Str("url", req.URL.String()).Msg("Dumping all headers for request")
			for k, v := range req.Header {
				log.Debug().Strs(k, v).Send()
			}
			http.Error(w, "Unauthorized user", http.StatusUnauthorized)
			return
		case SIMPLE, OIDC:
			if req.URL.Path != "login" {
				log.Debug().Str("url", req.URL.String()).Msg("Redirecting to login page")
				// The login page navigates to whatever comes back in redirectUrl, so
				// this has to be a plain relative path. A request for "//evil.com"
				// arrives here as a protocol-relative URL, which a browser follows
				// off-origin.
				target := auth.SafeRelativePath("/" + req.URL.String())
				if target == "" {
					target = "/"
				}
				login := path.Clean(h.config.Base+"/login") + "?" + url.Values{"redirectUrl": {target}}.Encode()
				http.Redirect(w, req, login, http.StatusTemporaryRedirect)
				return
			}
		}
	}

	// A signed-in user has nothing to do on the login page. A back swipe or a stale
	// tab lands here after the session is already set, so send them on to where
	// the login would have.
	if user != nil && req.URL.Path == "login" {
		target := auth.SafeRelativePath(req.URL.Query().Get("redirectUrl"))
		if target == "" {
			target = "/"
		}
		http.Redirect(w, req, base+target, http.StatusTemporaryRedirect)
		return
	}

	// authProvider is known to anyone who loads the login page anyway, and that
	// page needs it: under oidc it goes straight to the provider.
	config := map[string]any{
		"base":         base,
		"authProvider": h.config.Authorization.Provider,
	}

	// The login page renders one button per provider while nobody is
	// authenticated yet, so this sits outside the authorized block below. The
	// assertion is false when no OAuth provider is configured, and on the nil
	// Authorizer that provider "none" leaves behind.
	if oauth, ok := h.config.Authorization.Authorizer.(OAuthAuthorizer); ok {
		config["oauthProviders"] = oauth.Providers()
		config["passwordLogin"] = oauth.PasswordLoginEnabled()
	}

	// Build full config when authorized (no auth or authenticated user)
	if h.config.Authorization.Provider == NONE || user != nil {
		listed := h.listForPage(h.resolveLabels(req))
		hosts := h.visibleHosts(req)
		sort.Slice(hosts, func(i, j int) bool {
			return hosts[i].Name < hosts[j].Name
		})

		select {
		case containers := <-listed:
			if containers != nil {
				config["containers"] = containers
			}
		case <-time.After(pageListWait):
		}

		config["version"] = h.config.Version
		config["hostname"] = h.config.Hostname
		config["mode"] = h.config.Mode
		config["hosts"] = hosts
		config["disableAvatars"] = h.config.DisableAvatars
		config["disableSetupWizard"] = h.config.DisableSetupWizard
		config["releaseCheckMode"] = h.config.ReleaseCheckMode
		config["imageCheckMode"] = h.config.ImageCheckMode
		config["enableShell"] = h.config.EnableShell
		// Kept apart from enableShell, which settings shows as the configured
		// value: this is whether the shell answers on the name the page was
		// loaded from.
		config["shellHostAllowed"] = h.shellAllowedOnHost(req.Host)
		config["enableActions"] = h.config.EnableActions
		config["enableUpdates"] = h.config.EnableActions
		config["enableCleanup"] = h.config.EnableActions
		config["enableDownload"] = true
		config["enableNotifications"] = true
		config["enableCloud"] = true
		config["canLinkCloud"] = true
		// Runtime, not baked into the bundle, so pointing a dev instance at a
		// local cloud is one env var on this process — same as DOLIGENCE_URL,
		// which is the API half of the same override.
		config["cloudUrl"] = cloudWebURL()
		// Whether this instance is linked decides whether the page asks for the
		// cloud status and the recent-alerts history at all, so fetching it was a
		// round trip both of those queued behind: on an instance an ocean away
		// nothing cloud-shaped started until two round trips after first paint.
		// It comes out of memory here, so the shell may as well carry it.
		config["cloudConfig"] = h.cloudConfigPayload()
		config["dataPersisted"] = profile.Persisted()
		// The page counts what only the browser sees and POSTs it; this keeps it from
		// ever doing so under --no-analytics.
		config["noAnalytics"] = h.config.NoAnalytics
		// Decided here so the sidebar's "Add host" row costs no extra request.
		if _, ok := h.agentService(); ok && h.config.Mode == "server" {
			config["canAddHosts"] = h.setupCanWrite(req)
		}
		// Lets the page tell Dozzle's own container apart from other Dozzle
		// containers, since updating it replaces the process serving the page.
		if id := setupSelfID(); id != "" {
			config["selfContainerId"] = id
		}

		if user != nil {
			config["enableShell"] = h.config.EnableShell && user.Roles.Has(auth.Shell)
			config["enableActions"] = h.config.EnableActions && user.Roles.Has(auth.Actions)
			config["enableUpdates"] = h.config.EnableActions && user.Roles.Has(auth.Actions|auth.Update)
			config["enableCleanup"] = h.config.EnableActions && user.Roles.Has(auth.Actions|auth.Cleanup) && !h.actionLabels(req).Exists()
			config["enableDownload"] = user.Roles.Has(auth.Download)
			config["enableNotifications"] = user.Roles.Has(auth.Notifications)
			// Reading cloud-backed data is open to anyone signed in and is
			// confined to their own filter. The role only decides who may
			// repoint the instance at a cloud account.
			config["canLinkCloud"] = user.Roles.Has(auth.Cloud)
			config["user"] = user
			// The page hides actions on containers outside these. The server
			// checks them again on every action.
			if labels := h.actionLabels(req); labels.Exists() {
				config["actionLabels"] = labels["label"]
			}
		}

		// Forward proxy has no session of its own to clear, so the URL is the
		// whole logout. Under oidc the logout response says where to go, since
		// it carries the session's ID token.
		if h.config.Authorization.Provider == FORWARD_PROXY {
			if logoutURL := strings.TrimSpace(h.config.Authorization.LogoutUrl); logoutURL != "" {
				config["logoutUrl"] = logoutURL
			}
		}
	}

	profileUsername := profile.DefaultUsername
	if user != nil {
		profileUsername = user.Username
	}

	if loadedProfile, err := profile.Load(profileUsername); err == nil {
		config["profile"] = loadedProfile
	} else {
		config["profile"] = struct{}{}
	}

	manifest := h.viteManifest()
	entryJS, styles, preloads := entryAssets(manifest, entryModule)
	if page := pageModule(req.URL.Path); page != "" {
		// The browser would only learn about these once the entry has run. After the entry's own,
		// which is the order they are applied in when the page's script loads them.
		pageJS, pageStyles, pagePreloads := entryAssets(manifest, page)
		for _, file := range append(pagePreloads, pageJS) {
			if file != "" && file != entryJS && !slices.Contains(preloads, file) {
				preloads = append(preloads, file)
			}
		}
		for _, file := range pageStyles {
			if !slices.Contains(styles, file) {
				styles = append(styles, file)
			}
		}
	}

	data := map[string]any{
		"Config":  config,
		"Dev":     h.config.Dev,
		"Vite":    viteDevURL(),
		"Entry":   entryJS,
		"Styles":  styles,
		"Preload": preloads,
		"Base":    base,
	}
	file, err := h.content.Open("index.html")
	if err != nil {
		log.Fatal().Err(err).Msg("Could not open index.html")
	}
	page, err := io.ReadAll(file)
	if err != nil {
		log.Fatal().Err(err).Msg("Could not read index.html")
	}
	tmpl, err := template.New("index.html").Funcs(template.FuncMap{
		"marshal": func(v any) template.JS {
			var p []byte
			if h.config.Dev {
				p, _ = json.MarshalIndent(v, "", "  ")
			} else {
				p, _ = json.Marshal(v)
			}
			return template.JS(p)
		},
	}).Parse(string(page))
	if err != nil {
		log.Fatal().Err(err).Msg("Could not parse index.html")
	}

	// Rendered into memory first: a write fails whenever the browser goes away
	// mid-page, and that must not look like a broken template.
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		log.Error().Err(err).Msg("Could not execute index.html")
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer, done := compressedWriter(w, req)
	defer done()
	if _, err := buf.WriteTo(writer); err != nil {
		log.Debug().Err(err).Msg("Could not write index.html")
	}
}

const (
	// how much longer than the hosts the page waits for the container list
	pageListWait = 100 * time.Millisecond
	// the most containers the page carries; 500 with full Compose labels are 67 kB gzipped
	maxPageContainers = 500
)

// listForPage lists the containers the page can show before its event stream answers,
// or sends nil when it has to wait for the stream: too many of them, or a host that
// could not be listed, whose containers would read as gone.
func (h *handler) listForPage(labels container.ContainerLabels) <-chan []container.Container {
	// buffered, so a list that misses the page does not hold its goroutine
	listed := make(chan []container.Container, 1)
	// The k8s list has no timeout, so slow ones would pile up behind every page load.
	if h.config.Mode == "k8s" {
		listed <- nil
		return listed
	}
	go func() {
		containers, errs := h.hostService.ListAllContainers(labels)
		if len(errs) > 0 || len(containers) > maxPageContainers {
			containers = nil
		}
		// these are copies, and the stream sends the stats
		for i := range containers {
			containers[i].Stats = nil
		}
		listed <- containers
	}()
	return listed
}

// viteDevURL is where the dev page loads the Vite client and the entry module from.
// It is a runtime lookup rather than a constant so several worktrees can each run
// `just dev` at once, every one on its own pair of ports.
func viteDevURL() string {
	if url := os.Getenv("VITE_URL"); url != "" {
		return strings.TrimSuffix(url, "/")
	}
	port := os.Getenv("VITE_PORT")
	if port == "" {
		port = "5173"
	}
	return "http://localhost:" + port
}

// cacheControlFor keeps the year-long immutable cache for hashed files under assets/,
// which can always be busted by a new name. The unhashed root files (favicon.png,
// apple-touch-icon.png) cannot, so pinning them would strand a stale icon for a year.
func cacheControlFor(name string) string {
	if strings.HasPrefix(name, "assets/") {
		return "max-age=31536000, immutable"
	}
	return "max-age=3600"
}

const entryModule = "assets/main.ts"

// pageModule is the page a path opens, for the two that are opened the most. The
// others load their files once the entry has run.
func pageModule(path string) string {
	switch {
	case path == "":
		return "assets/pages/index.vue"
	case strings.HasPrefix(path, "app/"):
		return "assets/pages/app/[...path].vue"
	}
	return ""
}

// entryAssets resolves the entry chunk's script, every stylesheet it depends on, and
// every other chunk in its static import graph.
//
// Vite splits scoped component CSS into its own chunk, and a chunk statically imported by
// the entry gets no <link> of its own, so linking only the entry's `css` left those
// stylesheets to whichever lazy page happened to import them. Deep linking to a page that
// didn't (a container view) then rendered shared components unstyled until the user
// navigated somewhere that pulled the chunk in.
//
// The same walk yields the modulepreload list. Vite emits those hints when it owns
// index.html, but the page is a Go template served from public/, so without them the
// browser only discovers a chunk after parsing the one that imports it, serializing the
// graph into several round trips.
func entryAssets(manifest map[string]any, entry string) (string, []string, []string) {
	chunk, ok := manifest[entry].(map[string]any)
	if !ok {
		return "", nil, nil
	}

	file, _ := chunk["file"].(string)

	seen := make(map[string]bool)
	styles := make([]string, 0, 4)
	preloads := make([]string, 0, 32)
	var collect func(key string)
	collect = func(key string) {
		if seen[key] {
			return
		}
		seen[key] = true

		chunk, ok := manifest[key].(map[string]any)
		if !ok {
			return
		}

		// The entry itself is already requested by the <script> tag.
		if f, ok := chunk["file"].(string); ok && key != entry {
			preloads = append(preloads, f)
		}

		// Imports first, matching the order Vite itself emits, so the entry's stylesheet
		// (Tailwind's) keeps the last word in the cascade.
		if imports, ok := chunk["imports"].([]any); ok {
			for _, i := range imports {
				if name, ok := i.(string); ok {
					collect(name)
				}
			}
		}

		if css, ok := chunk["css"].([]any); ok {
			for _, c := range css {
				name, ok := c.(string)
				if ok && !seen[name] {
					seen[name] = true
					styles = append(styles, name)
				}
			}
		}
	}
	collect(entry)

	return file, styles, preloads
}

// viteManifest is read once, since parsing it took most of the time of a page. It is part of the binary;
// with LIVE_FS, a new build needs a restart.
func (h *handler) viteManifest() map[string]any {
	h.manifestOnce.Do(func() { h.parsedManifest = h.readManifest() })
	return h.parsedManifest
}

func (h *handler) readManifest() map[string]any {
	if h.config.Dev {
		return map[string]any{}
	} else {
		file, err := h.content.Open(".vite/manifest.json")
		if err != nil {
			// this should only happen during test. In production, the file is embedded in the binary and checked in main.go
			return map[string]any{}
		}
		bytes, err := io.ReadAll(file)
		if err != nil {
			log.Fatal().Err(err).Msg("Could not read .vite/manifest.json")
		}
		var manifest map[string]any
		err = json.Unmarshal(bytes, &manifest)
		if err != nil {
			log.Fatal().Err(err).Msg("Could not unmarshal .vite/manifest.json")
		}
		return manifest
	}
}
