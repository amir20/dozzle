package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/config"
	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/imagecheck"
	"github.com/amir20/dozzle/internal/updatepolicy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeDelay(t *testing.T, days int) {
	t.Helper()
	require.NoError(t, config.Update(setupConfigPath, func(f *config.File) { f.AutoUpdateDelay = &days }))
}

// restartSeen drops what the process remembers, as a restart does.
func restartSeen() { seenImages.path = "" }

func available(digest string) imagecheck.Result {
	return imagecheck.Result{Status: imagecheck.StatusUpdateAvailable, RemoteDigest: digest}
}

func TestUpdateDelay_ContainerWaitsThenUpdates(t *testing.T) {
	setupTestEnv(t, true)
	writeDelay(t, 3)
	redis := container.Container{ID: "bbb", Name: "redis", Host: "nas", State: "running", Labels: map[string]string{updatepolicy.Label: "auto"}}
	client := &checkingClientService{results: map[string]imagecheck.Result{"bbb": available("sha256:a")}}
	s := &autoUpdateScheduler{config: &serverActions, hostService: &fleetHosts{containers: []container.Container{redis}, client: client}}
	updates := func(now time.Time) bool {
		restartSeen()
		outdated, _ := s.outdatedScheduledContainers(context.Background(), now)
		return len(outdated) == 1
	}

	// The first run started 10 minutes late and the last one on time.
	assert.False(t, updates(at(14, "03:10")), "first seen")
	assert.False(t, updates(at(16, "03:01")), "two days in")
	assert.True(t, updates(at(17, "03:01")), "three days in, whatever the random start")

	client.results["bbb"] = available("sha256:b")
	assert.False(t, updates(at(17, "03:01")), "a newer image starts its own wait")

	writeDelay(t, 0)
	assert.True(t, updates(at(17, "03:01")), "no delay, no wait")
}

func TestUpdateDelay_DozzleWaitsToo(t *testing.T) {
	setupTestEnv(t, true)
	rec := stubAutoUpdate(t, imagecheck.StatusUpdateAvailable)
	writeSchedule(t, "daily", "03:00")
	writeDelay(t, 3)
	s := newTestScheduler(serverActions)
	for day, want := range []int{0, 0, 0, 1} {
		s.tick(context.Background(), at(14+day, "03:00"))
		_, starts := rec.counts()
		assert.Equal(t, want, starts, "%d days in", day)
	}
}

// A file nobody can read may say to wait, so it must not let held updates through.
func TestUpdateDelay_BrokenFileKeepsWaiting(t *testing.T) {
	zero, daily, three := 0, "daily", "03:00"
	for name, tc := range map[string]struct {
		yaml  string
		env   *int
		waits bool
	}{
		"bad delay":          {yaml: "autoUpdateDelay: 3 days\n", waits: true},
		"bad syntax":         {yaml: "autoUpdateDelay: 3\n\t: [", waits: true},
		"env var still wins": {yaml: "autoUpdateDelay: 3 days\n", env: &zero},
		"no delay set":       {yaml: "enableActions: true\n"},
	} {
		t.Run(name, func(t *testing.T) {
			setupTestEnv(t, true)
			rec := stubAutoUpdate(t, imagecheck.StatusUpdateAvailable)
			require.NoError(t, os.WriteFile(setupConfigPath, []byte(tc.yaml), 0644))
			setup := serverActions
			setup.Setup.LockedAutoUpdate, setup.Setup.AutoUpdateMode, setup.Setup.AutoUpdateTime = true, &daily, &three
			setup.Setup.AutoUpdateDelay = tc.env
			newTestScheduler(setup).tick(context.Background(), at(14, "03:00"))
			_, starts := rec.counts()
			assert.Equal(t, tc.waits, starts == 0)
		})
	}
}

// Off must stay exactly what it was: nothing waits and nothing is written.
func TestUpdateDelay_OffWritesNothing(t *testing.T) {
	setupTestEnv(t, true)
	result := available("sha256:a")
	_, wait := waiting(loadUpdateDelay(SetupConfig{}), result, at(14, "03:00"))
	assert.False(t, wait)
	assert.NoFileExists(t, filepath.Join(filepath.Dir(setupConfigPath), "auto-update-seen.json"))
}

func TestUpdateDelay_SeenFile(t *testing.T) {
	setupTestEnv(t, true)
	path := filepath.Join(filepath.Dir(setupConfigPath), "auto-update-seen.json")
	first := at(1, "03:00")
	seenImages.firstSeen("sha256:old", first)
	restartSeen()
	assert.True(t, first.Equal(seenImages.firstSeen("sha256:old", at(2, "03:00"))), "survives a restart")

	seenImages.firstSeen("sha256:new", first.AddDate(0, 0, 90))
	restartSeen()
	assert.NotContains(t, readSeenImages(path), "sha256:old", "long gone images are forgotten")

	require.NoError(t, os.WriteFile(path, []byte("{broken"), 0644))
	restartSeen()
	now := at(20, "03:00")
	assert.True(t, now.Equal(seenImages.firstSeen("sha256:new", now)), "a broken file starts the wait again")
}

// The wait counts in memory when /data cannot be written, or nothing would ever update.
func TestUpdateDelay_UnwritableData(t *testing.T) {
	setupTestEnv(t, true)
	setupConfigPath = filepath.Join(t.TempDir(), "missing", "dozzle.yml")
	result := available("sha256:a")
	_, wait := waiting(3, result, at(14, "03:00"))
	assert.True(t, wait)
	_, wait = waiting(3, result, at(17, "03:00"))
	assert.False(t, wait)
}

func TestUpdateDelay_ImageCheckSaysFirstSeen(t *testing.T) {
	setupTestEnv(t, true)
	writeDelay(t, 7)
	redis := container.Container{ID: "bbb", Name: "redis", Host: "nas", State: "running"}
	client := &checkingClientService{results: map[string]imagecheck.Result{"bbb": available("sha256:a")}}
	h := &handler{
		config:      &Config{Base: "/", Mode: "server", Authorization: Authorization{Provider: NONE}, ImageCheckMode: imagecheck.ModeAutomatic},
		hostService: &fleetHosts{containers: []container.Container{redis}, client: client},
	}
	check := func() string {
		rr := httptest.NewRecorder()
		h.checkAllImageUpdates(rr, httptest.NewRequest(http.MethodGet, "/api/image/check", nil))
		return rr.Body.String()
	}
	assert.Contains(t, check(), `"firstSeen"`)
	writeDelay(t, 0)
	assert.NotContains(t, check(), `"firstSeen"`)
}

func TestSetup_AutoUpdateDelay(t *testing.T) {
	setupTestEnv(t, true)
	h := setupNoneHandler(time.Now(), SetupConfig{})
	assert.Equal(t, 0, getSetupState(t, h).AutoUpdate.Delay)

	require.Equal(t, http.StatusNoContent, doSetup(h, "PATCH", "/api/setup/config", `{"autoUpdateDelay":3}`).Code)
	assert.Equal(t, 3, getSetupState(t, h).AutoUpdate.Delay)
	for _, bad := range []string{"-1", "31"} {
		assert.Equal(t, http.StatusBadRequest, doSetup(h, "PATCH", "/api/setup/config", `{"autoUpdateDelay":`+bad+`}`).Code)
	}

	days := 7
	locked := setupNoneHandler(time.Now(), SetupConfig{AutoUpdateDelay: &days})
	state := getSetupState(t, locked)
	assert.Equal(t, 7, state.AutoUpdate.Delay, "the env var wins over dozzle.yml")
	assert.True(t, state.Locked.AutoUpdateDelay)
	assert.Equal(t, http.StatusConflict, doSetup(locked, "PATCH", "/api/setup/config", `{"autoUpdateDelay":3}`).Code)
}
