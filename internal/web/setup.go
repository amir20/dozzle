package web

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/config"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/profile"
	"github.com/amir20/dozzle/internal/selfupdate"
	"github.com/amir20/dozzle/internal/updatepolicy"
	"github.com/rs/zerolog/log"
)

// setupWindow is how long an install with no auth accepts setup writes from
// anyone who can reach it.
const setupWindow = 15 * time.Minute

// Seams for tests. None of these change at runtime.
var (
	setupConfigPath   = config.Path
	setupPersisted    = profile.Persisted
	setupSelfID       = selfupdate.SelfID
	setupRestartDelay = 500 * time.Millisecond
	// setupRestarter restarts this process's own container. nil means use the
	// local docker client.
	setupRestarter func(h *handler, id string) error
)

var setupUsernamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

type setupLocked struct {
	AuthProvider  bool `json:"authProvider"`
	EnableActions bool `json:"enableActions"`
	EnableShell   bool `json:"enableShell"`
	// AutoUpdate is true when the schedule is fixed by either of its flags;
	// AutoUpdateMode and AutoUpdateTime say which, so the page names the right
	// one.
	AutoUpdate     bool `json:"autoUpdate"`
	AutoUpdateMode bool `json:"autoUpdateMode"`
	AutoUpdateTime bool `json:"autoUpdateTime"`
	// UpdateContainers is which containers the schedule updates.
	UpdateContainers bool `json:"updateContainers"`
	AutoUpdateDelay  bool `json:"autoUpdateDelay"`
	// AutoPruneMode and AutoPruneTime say which of the clean up schedule's
	// two settings a flag or env var fixed.
	AutoPruneMode bool `json:"autoPruneMode"`
	AutoPruneTime bool `json:"autoPruneTime"`
}

type setupPending struct {
	AuthProvider  *string `json:"authProvider,omitempty"`
	EnableActions *bool   `json:"enableActions,omitempty"`
	EnableShell   *bool   `json:"enableShell,omitempty"`
}

type setupAutoUpdate struct {
	Mode           string `json:"mode"`
	Time           string `json:"time"`
	Supported      bool   `json:"supported"`
	Reason         string `json:"reason,omitempty"`
	Image          string `json:"image"`
	CurrentVersion string `json:"currentVersion"`
	// Containers is which containers the schedule updates besides Dozzle:
	// off, labelled or all.
	Containers updatepolicy.Mode `json:"containers"`
	// Delay is how many days a newer image waits before the schedule installs it.
	Delay int `json:"delay"`
	// Zone names the time zone Time is in: this process's local zone, which in
	// a container is UTC unless TZ is set. E.g. "UTC" or "PDT".
	Zone string `json:"zone"`
}

// setupAutoPrune is the clean up schedule, which the reclaimable popover shows
// and changes unless --auto-cleanup or --auto-cleanup-time fixes it.
type setupAutoPrune struct {
	Mode    string                 `json:"mode"`
	Time    string                 `json:"time"`
	Zone    string                 `json:"zone"`
	Kinds   container.PruneOptions `json:"kinds"`
	LastRun *autoPruneRun          `json:"lastRun,omitempty"`
}

type setupState struct {
	Mode            string       `json:"mode"`
	DataPersisted   bool         `json:"dataPersisted"`
	AuthProvider    string       `json:"authProvider"`
	UsersFileExists bool         `json:"usersFileExists"`
	EnableActions   bool         `json:"enableActions"`
	EnableShell     bool         `json:"enableShell"`
	Locked          setupLocked  `json:"locked"`
	Pending         setupPending `json:"pending"`
	CanRestart      bool         `json:"canRestart"`
	WindowOpen      bool         `json:"windowOpen"`
	CanWrite        bool         `json:"canWrite"`
	// CanWriteUpdates is CanWrite for the update schedule and which containers
	// it updates, which stay writable after the no-login window closes.
	CanWriteUpdates bool            `json:"canWriteUpdates"`
	AutoUpdate      setupAutoUpdate `json:"autoUpdate"`
	AutoPrune       setupAutoPrune  `json:"autoPrune"`
	Agents          []setupAgent    `json:"agents"`
	CanAddAgents    bool            `json:"canAddAgents"`
	// CustomCert means agents need this hub's cert pair, not the default one.
	CustomCert bool `json:"customCert"`
}

func setupDataDir() string {
	return filepath.Dir(setupConfigPath)
}

func setupUsersFileExists() bool {
	for _, name := range []string{"users.yml", "users.yaml"} {
		if _, err := os.Stat(filepath.Join(setupDataDir(), name)); err == nil {
			return true
		}
	}
	return false
}

// SetupWindowStart is when the no-login window of this process opens, or the
// zero time when it never does.
//
// The window exists for a brand new install, where nobody has configured
// anything yet. An install that already has data from earlier runs never gets
// one: before this, a stranger could not turn on shell on a running Dozzle
// without editing its compose file, and a reboot or an image update must not
// change that.
//
// The first window's start is written to dozzle.yml when it opens, so /data is
// never empty again and no later start counts as fresh. A restart the wizard
// triggered carries the previous window's start forward,
// so first-time setup survives the restart that turns login on, and calling
// restart just before the window closes cannot keep it open.
func SetupWindowStart(now time.Time, freshInstall bool) time.Time {
	if file, err := config.Load(setupConfigPath); err == nil && file.SetupWindowStartedAt != nil {
		since := now.Sub(*file.SetupWindowStartedAt)
		if since >= 0 && since < setupWindow {
			return *file.SetupWindowStartedAt
		}
	}
	if !freshInstall {
		return time.Time{}
	}
	// Record the first window, so a later start never sees an empty /data and
	// opens another. Fail closed when it cannot be recorded.
	if err := config.Update(setupConfigPath, func(c *config.File) { c.SetupWindowStartedAt = &now }); err != nil {
		log.Error().Err(err).Msg("could not record the setup window, leaving it closed")
		return time.Time{}
	}
	return now
}

func (h *handler) setupWindowOpen() bool {
	return h.config.Authorization.Provider == NONE && time.Since(h.config.Setup.StartedAt) < setupWindow
}

func (h *handler) setupCanWrite(r *http.Request) bool {
	if h.config.Authorization.Provider == NONE {
		return h.setupWindowOpen()
	}
	user := auth.UserFromContext(r.Context())
	// Setup is for someone who holds every role and sees every container. An
	// empty roles key means all, so the roles alone can't tell an admin from a
	// user confined by a filter, and setup applies to the whole instance. Its
	// auto-update and clean up schedules act on every container, so a user
	// whose actions are confined by action_filters can't write it either.
	return user != nil && user.Roles&auth.All == auth.All && !h.actionsRestricted(r)
}

// setupCanWriteUpdates is setupCanWrite for the auto-update settings. Without
// a login, and with actions on, they stay writable after the window closes:
// they only decide when Dozzle does what it may already do, and anyone
// reaching it can already update a container by hand. With actions off that
// is not true, and a schedule saved now would start unseen once actions are
// turned on, so the window applies. Login, actions and shell always keep it.
// With a login, it is the same admin rule as everything else.
func (h *handler) setupCanWriteUpdates(r *http.Request) bool {
	if h.config.Authorization.Provider == NONE {
		return h.config.EnableActions || h.setupCanWrite(r)
	}
	return h.setupCanWrite(r)
}

func (h *handler) setupCanRestart() bool {
	return h.config.Mode == "server" && setupSelfID() != ""
}

// setupPendingChanges lists what dozzle.yml asks for that this process is not
// running with, i.e. what a restart would change. A locked setting ignores the
// file, so it is never pending.
func (h *handler) setupPendingChanges() (setupPending, config.File, error) {
	var p setupPending
	file, err := config.Load(setupConfigPath)
	if err != nil {
		return p, file, err
	}
	locked := h.config.Setup
	if !locked.LockedAuthProvider && file.AuthProvider != nil && *file.AuthProvider != string(h.config.Authorization.Provider) {
		p.AuthProvider = file.AuthProvider
	}
	if !locked.LockedEnableActions && file.EnableActions != nil && *file.EnableActions != h.config.EnableActions {
		p.EnableActions = file.EnableActions
	}
	if !locked.LockedEnableShell && file.EnableShell != nil && *file.EnableShell != h.config.EnableShell {
		p.EnableShell = file.EnableShell
	}
	return p, file, nil
}

func (h *handler) getSetup(w http.ResponseWriter, r *http.Request) {
	pending, file, err := h.setupPendingChanges()
	if err != nil {
		log.Error().Err(err).Msg("could not read setup config")
		http.Error(w, "could not read dozzle.yml", http.StatusInternalServerError)
		return
	}
	_, canAddAgents := h.agentService()
	settings := autoUpdateFrom(h.config.Setup, file)
	prune := autoPruneFrom(h.config.Setup, file)
	support := checkAutoUpdateSupport(r.Context(), h.config, h.hostService)

	agents := h.setupAgents(file)
	if h.restrictedUser(r) {
		visible := h.visibleHostIDs(r)
		agents = slices.DeleteFunc(agents, func(a setupAgent) bool { return !visible[a.HostID] })
	}

	state := setupState{
		Mode:            h.config.Mode,
		DataPersisted:   setupPersisted(),
		AuthProvider:    string(h.config.Authorization.Provider),
		UsersFileExists: setupUsersFileExists(),
		EnableActions:   h.config.EnableActions,
		EnableShell:     h.config.EnableShell,
		Locked: setupLocked{
			AuthProvider:   h.config.Setup.LockedAuthProvider,
			EnableActions:  h.config.Setup.LockedEnableActions,
			EnableShell:    h.config.Setup.LockedEnableShell,
			AutoUpdate:     h.config.Setup.LockedAutoUpdate,
			AutoUpdateMode: h.config.Setup.AutoUpdateMode != nil,
			AutoUpdateTime: h.config.Setup.AutoUpdateTime != nil,

			UpdateContainers: h.config.Setup.UpdateContainers != nil,
			AutoUpdateDelay:  h.config.Setup.AutoUpdateDelay != nil,
			AutoPruneMode:    h.config.Setup.AutoPruneMode != nil,
			AutoPruneTime:    h.config.Setup.AutoPruneTime != nil,
		},
		Pending:    pending,
		CanRestart: h.setupCanRestart(),
		WindowOpen: h.setupWindowOpen(),
		CanWrite:   h.setupCanWrite(r),

		CanWriteUpdates: h.setupCanWriteUpdates(r),
		AutoUpdate: setupAutoUpdate{
			Mode:           settings.Mode,
			Time:           settings.Time,
			Supported:      support.Supported,
			Reason:         support.Reason,
			Image:          support.Image,
			CurrentVersion: h.config.Version,
			Containers:     updateModeFrom(h.config.Setup, file),
			Delay:          updateDelayFrom(h.config.Setup, file),
			Zone:           serverZone(time.Now()),
		},
		AutoPrune: setupAutoPrune{
			Mode:    prune.Mode,
			Time:    prune.Time,
			Zone:    serverZone(time.Now()),
			Kinds:   file.ScheduledAutoPruneKinds(),
			LastRun: lastAutoPrune(),
		},
		Agents:       agents,
		CanAddAgents: canAddAgents,
		CustomCert:   h.config.Setup.CustomCert,
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(state); err != nil {
		log.Error().Err(err).Msg("error encoding setup state")
	}
}

// serverZone names the time zone the schedule runs in, this process's local
// zone.
func serverZone(now time.Time) string {
	name, _ := now.Zone()
	return name
}

// isJSONRequest reports whether r declares a JSON body. A cross-site form can
// only send text/plain, form or multipart bodies without a CORS preflight, so
// requiring JSON keeps another origin from driving a write endpoint.
func isJSONRequest(r *http.Request) bool {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return mt == "application/json"
}

// requireJSON refuses a request that isn't application/json, for POST routes
// that would otherwise run on a cross-site text/plain form or fetch.
func requireJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isJSONRequest(r) {
			http.Error(w, "expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// decodeSetupBody decodes a JSON body, refusing any other media type. With no
// login (or a cookie session) a cross-site form could otherwise call these
// routes from any page the user visits.
func decodeSetupBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if !isJSONRequest(r) {
		http.Error(w, "expected application/json", http.StatusUnsupportedMediaType)
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return false
	}
	return true
}

type setupAccountRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Email    string `json:"email"`
}

// createSetupAccount writes the first users.yml and switches dozzle.yml to
// simple auth. It takes effect on the next restart.
func (h *handler) createSetupAccount(w http.ResponseWriter, r *http.Request) {
	if !h.setupCanWrite(r) {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	if !setupPersisted() {
		http.Error(w, "data directory is not persisted", http.StatusPreconditionFailed)
		return
	}
	if h.config.Setup.LockedAuthProvider {
		http.Error(w, "auth provider is set by flag or env", http.StatusConflict)
		return
	}
	if setupUsersFileExists() {
		http.Error(w, "users file already exists", http.StatusConflict)
		return
	}

	var req setupAccountRequest
	if !decodeSetupBody(w, r, &req) {
		return
	}
	if !setupUsernamePattern.MatchString(req.Username) {
		http.Error(w, "invalid username", http.StatusBadRequest)
		return
	}
	if len(req.Password) < 8 {
		http.Error(w, "password must be at least 8 characters", http.StatusBadRequest)
		return
	}
	// bcrypt refuses more, and GenerateUsers exits the process when it does.
	if len(req.Password) > 72 {
		http.Error(w, "password must be at most 72 bytes", http.StatusBadRequest)
		return
	}

	buffer := auth.GenerateUsers(auth.User{
		Username: req.Username,
		Name:     req.Username,
		Email:    req.Email,
		Password: req.Password,
	}, true)

	// O_EXCL so two concurrent requests cannot both write an account.
	path := filepath.Join(setupDataDir(), "users.yml")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		http.Error(w, "users file already exists", http.StatusConflict)
		return
	}
	if err != nil {
		log.Error().Err(err).Msg("could not create users file")
		http.Error(w, "could not write users file", http.StatusInternalServerError)
		return
	}
	if _, err := f.Write(buffer.Bytes()); err != nil {
		f.Close()
		os.Remove(path)
		log.Error().Err(err).Msg("could not write users file")
		http.Error(w, "could not write users file", http.StatusInternalServerError)
		return
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		log.Error().Err(err).Msg("could not write users file")
		http.Error(w, "could not write users file", http.StatusInternalServerError)
		return
	}

	provider := string(SIMPLE)
	if err := config.Update(setupConfigPath, func(c *config.File) { c.AuthProvider = &provider }); err != nil {
		// A leftover users.yml would turn every retry into a 409.
		os.Remove(path)
		log.Error().Err(err).Msg("could not update dozzle.yml")
		http.Error(w, "could not write dozzle.yml", http.StatusInternalServerError)
		return
	}

	log.Info().Str("username", req.Username).Msg("setup created the first account")
	w.WriteHeader(http.StatusCreated)
}

type setupAuthRequest struct {
	Provider string `json:"provider"`
}

func (h *handler) updateSetupAuth(w http.ResponseWriter, r *http.Request) {
	if !h.setupCanWrite(r) {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	if !setupPersisted() {
		http.Error(w, "data directory is not persisted", http.StatusPreconditionFailed)
		return
	}
	if h.config.Setup.LockedAuthProvider {
		http.Error(w, "auth provider is set by flag or env", http.StatusConflict)
		return
	}

	var req setupAuthRequest
	if !decodeSetupBody(w, r, &req) {
		return
	}
	if req.Provider != string(FORWARD_PROXY) {
		http.Error(w, "unsupported provider", http.StatusBadRequest)
		return
	}

	provider := req.Provider
	if err := config.Update(setupConfigPath, func(c *config.File) { c.AuthProvider = &provider }); err != nil {
		log.Error().Err(err).Msg("could not update dozzle.yml")
		http.Error(w, "could not write dozzle.yml", http.StatusInternalServerError)
		return
	}

	log.Info().Str("provider", provider).Msg("setup changed the auth provider")
	w.WriteHeader(http.StatusNoContent)
}

type setupAutoUpdateRequest struct {
	Mode string `json:"mode"`
	Time string `json:"time"`
}

type setupAutoPruneRequest struct {
	setupAutoUpdateRequest
	Kinds *container.PruneOptions `json:"kinds,omitempty"`
}

type setupConfigRequest struct {
	EnableActions *bool                   `json:"enableActions"`
	EnableShell   *bool                   `json:"enableShell"`
	AutoUpdate    *setupAutoUpdateRequest `json:"autoUpdate"`
	AutoPrune     *setupAutoPruneRequest  `json:"autoPrune"`
	// UpdateContainers is off, labelled or all. Like the schedule it applies at
	// the next run.
	UpdateContainers *string `json:"updateContainers"`
	// AutoUpdateDelay is in days, and applies at the next run too.
	AutoUpdateDelay *int `json:"autoUpdateDelay"`
}

// updateSetupConfig only writes dozzle.yml. Action and shell routes are decided
// at startup, so nothing here turns them on without a restart. The auto-update
// schedule is the exception: the scheduler re-reads the file every minute.
func (h *handler) updateSetupConfig(w http.ResponseWriter, r *http.Request) {
	// The body decides which rule applies: only the auto-update settings may be
	// changed outside the no-login window.
	var req setupConfigRequest
	if !decodeSetupBody(w, r, &req) {
		return
	}
	onlyUpdates := req.EnableActions == nil && req.EnableShell == nil
	if !h.setupCanWrite(r) && !(onlyUpdates && h.setupCanWriteUpdates(r)) {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}

	// Same as the login routes: a dozzle.yml outside a volume is gone on the next
	// recreate, and the setting with it.
	if !setupPersisted() {
		http.Error(w, "data directory is not persisted", http.StatusPreconditionFailed)
		return
	}
	if (req.EnableActions != nil && h.config.Setup.LockedEnableActions) ||
		(req.EnableShell != nil && h.config.Setup.LockedEnableShell) ||
		(req.AutoUpdate != nil && h.config.Setup.LockedAutoUpdate) ||
		(req.UpdateContainers != nil && h.config.Setup.UpdateContainers != nil) ||
		(req.AutoUpdateDelay != nil && h.config.Setup.AutoUpdateDelay != nil) ||
		(req.AutoPrune != nil && (h.config.Setup.AutoPruneMode != nil || h.config.Setup.AutoPruneTime != nil)) {
		http.Error(w, "setting is set by flag or env", http.StatusConflict)
		return
	}

	if req.AutoUpdate != nil && (!config.ValidAutoUpdateMode(req.AutoUpdate.Mode) || !config.ValidAutoUpdateTime(req.AutoUpdate.Time)) {
		http.Error(w, "invalid auto update schedule", http.StatusBadRequest)
		return
	}

	if req.AutoPrune != nil && (!config.ValidAutoUpdateMode(req.AutoPrune.Mode) || !config.ValidAutoUpdateTime(req.AutoPrune.Time)) {
		http.Error(w, "invalid clean up schedule", http.StatusBadRequest)
		return
	}
	if req.AutoPrune != nil && req.AutoPrune.Kinds != nil {
		// Never scheduled, so volumes alone is the same as no kind at all.
		req.AutoPrune.Kinds.Volumes = false
		if req.AutoPrune.Mode != config.AutoUpdateOff && !req.AutoPrune.Kinds.Any() {
			http.Error(w, "invalid clean up kinds", http.StatusBadRequest)
			return
		}
	}

	if req.UpdateContainers != nil && !updatepolicy.ValidMode(*req.UpdateContainers) {
		http.Error(w, "invalid container mode", http.StatusBadRequest)
		return
	}
	if req.AutoUpdateDelay != nil && !config.ValidAutoUpdateDelay(*req.AutoUpdateDelay) {
		http.Error(w, "invalid auto update delay", http.StatusBadRequest)
		return
	}

	if req.EnableActions != nil || req.EnableShell != nil || req.AutoUpdate != nil || req.AutoPrune != nil || req.UpdateContainers != nil || req.AutoUpdateDelay != nil {
		err := config.Update(setupConfigPath, func(c *config.File) {
			if req.UpdateContainers != nil {
				c.UpdateContainers = req.UpdateContainers
			}
			if req.AutoUpdateDelay != nil {
				c.AutoUpdateDelay = req.AutoUpdateDelay
			}
			if req.AutoUpdate != nil {
				mode, at := req.AutoUpdate.Mode, req.AutoUpdate.Time
				c.AutoUpdate = &mode
				c.AutoUpdateTime = &at
			}
			if req.AutoPrune != nil {
				mode, at := req.AutoPrune.Mode, req.AutoPrune.Time
				c.AutoPrune = &mode
				c.AutoPruneTime = &at
				if req.AutoPrune.Kinds != nil {
					c.AutoPruneKinds = &config.AutoPruneKinds{PruneOptions: *req.AutoPrune.Kinds}
				}
			}
			if req.EnableActions != nil {
				c.EnableActions = req.EnableActions
			}
			if req.EnableShell != nil {
				c.EnableShell = req.EnableShell
			}
		})
		if err != nil {
			log.Error().Err(err).Msg("could not update dozzle.yml")
			http.Error(w, "could not write dozzle.yml", http.StatusInternalServerError)
			return
		}
	}

	if req.UpdateContainers != nil {
		log.Info().Str("containers", *req.UpdateContainers).Msg("setup changed which containers auto update")
	}
	if req.AutoUpdateDelay != nil {
		log.Info().Int("days", *req.AutoUpdateDelay).Msg("setup changed how long auto update waits")
	}
	if req.AutoPrune != nil {
		log.Info().Str("mode", req.AutoPrune.Mode).Str("time", req.AutoPrune.Time).Msg("changed the clean up schedule")
	}
	if req.AutoUpdate != nil {
		log.Info().Str("mode", req.AutoUpdate.Mode).Str("time", req.AutoUpdate.Time).Msg("setup changed the auto update schedule")
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) restartSetup(w http.ResponseWriter, r *http.Request) {
	pending, _, err := h.setupPendingChanges()
	if err != nil {
		log.Error().Err(err).Msg("could not read setup config")
		http.Error(w, "could not read dozzle.yml", http.StatusInternalServerError)
		return
	}
	allowed := h.setupCanWrite(r)
	if !allowed && h.config.Authorization.Provider == NONE {
		// Turning login on must never be stranded behind a closed window: the
		// restart that applies it is what protects the install. The login routes
		// only write while the window is open, so a pending provider was chosen
		// then (or by whoever can edit dozzle.yml).
		allowed = pending.AuthProvider != nil
	}
	if !allowed {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}
	if pending == (setupPending{}) {
		http.Error(w, "nothing to apply", http.StatusConflict)
		return
	}
	if !h.setupCanRestart() {
		http.Error(w, "cannot restart this process", http.StatusConflict)
		return
	}
	if h.config.Authorization.Provider == NONE {
		// Carry this window into the next process so restarting cannot extend it.
		started := h.config.Setup.StartedAt
		if err := config.Update(setupConfigPath, func(c *config.File) { c.SetupWindowStartedAt = &started }); err != nil {
			log.Error().Err(err).Msg("could not update dozzle.yml")
			http.Error(w, "could not write dozzle.yml", http.StatusInternalServerError)
			return
		}
	}

	id := setupSelfID()
	restart := setupRestarter
	if restart == nil {
		restart = restartOwnContainer
	}

	w.WriteHeader(http.StatusAccepted)
	log.Info().Str("container", id).Msg("setup is restarting dozzle")
	time.AfterFunc(setupRestartDelay, func() {
		if err := restart(h, id); err != nil {
			log.Error().Err(err).Msg("setup could not restart dozzle")
		}
	})
}

// restartOwnContainer goes straight to the local docker clients rather than
// FindContainer, whose label filters may well exclude Dozzle itself.
func restartOwnContainer(h *handler, id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var lastErr error = errors.New("own container not found on any local client")
	for _, client := range h.hostService.LocalClients() {
		if _, err := client.FindContainer(ctx, id); err != nil {
			lastErr = err
			continue
		}
		return client.ContainerActions(ctx, container.Restart, id)
	}
	return lastErr
}
