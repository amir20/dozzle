package web

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/amir20/dozzle/internal/config"
	"github.com/amir20/dozzle/internal/imagecheck"
	"github.com/amir20/dozzle/internal/utils"
	"github.com/rs/zerolog/log"
)

// How long a newer image waits before the auto-update schedule installs it, so
// a bad release has time to be noticed. The wait counts from when Dozzle first
// saw the image. The build date in the image is set by whoever built it, so it
// proves nothing about how long the image has been out.

// loadUpdateDelay reads the delay in days, with the flag or env var winning.
func loadUpdateDelay(setup SetupConfig) int {
	file, err := config.Load(setupConfigPath)
	if err != nil {
		log.Warn().Err(err).Msg("auto update: could not read the delay from dozzle.yml")
		if setup.AutoUpdateDelay == nil && updateDelayFrom(setup, file) == 0 {
			// The file may say to wait, and a value that does not parse reads as 0.
			// Installing what is held back is the worse mistake.
			return config.MaxAutoUpdateDelay
		}
	}
	return updateDelayFrom(setup, file)
}

func updateDelayFrom(setup SetupConfig, file config.File) int {
	days := 0
	if file.AutoUpdateDelay != nil {
		days = *file.AutoUpdateDelay
	}
	if setup.AutoUpdateDelay != nil {
		days = *setup.AutoUpdateDelay
	}
	// Like the rest of the schedule, a value out of range in dozzle.yml is not fatal.
	return min(max(days, 0), config.MaxAutoUpdateDelay)
}

// waitSlack ends a wait a little early. A run starts a random few minutes after
// the scheduled time, so without it a 3 day wait could miss its run by a minute
// and take 4.
const waitSlack = time.Hour

// addFirstSeen sets when result's update was first seen, for the page to say how
// long it still waits. The first call for an image starts its wait.
func addFirstSeen(days int, result *imagecheck.Result, now time.Time) {
	if days == 0 || !result.UpdateAvailable() {
		return
	}
	first := seenImages.firstSeen(result.RemoteDigest, now)
	result.FirstSeen = &first
}

// waiting reports whether the schedule must leave result's update alone, and
// until when.
//
// shortcut: this holds for the digest the check found, and the update then pulls
// the tag. A tag that moves in the minutes between installs an image that never
// waited. Pull by digest if that matters.
func waiting(days int, result imagecheck.Result, now time.Time) (time.Time, bool) {
	addFirstSeen(days, &result, now)
	if result.FirstSeen == nil {
		return time.Time{}, false
	}
	until := result.FirstSeen.Local().AddDate(0, 0, days).Add(-waitSlack)
	return until, now.Before(until)
}

// seenImage is when an image was first and last offered as an update. Last is
// only kept to the day.
type seenImage struct {
	First time.Time `json:"first"`
	Last  time.Time `json:"last"`
}

// forgetSeenAfter is how long an image nobody offers any more is remembered. It
// is longer than the longest wait plus a weekly run.
const forgetSeenAfter = 60 * 24 * time.Hour

// seenStore remembers images by digest, in a file next to dozzle.yml so a
// restart does not start every wait again.
type seenStore struct {
	mu     sync.Mutex
	path   string
	images map[string]seenImage
}

var seenImages seenStore

func (s *seenStore) firstSeen(digest string, now time.Time) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if path := filepath.Join(filepath.Dir(setupConfigPath), "auto-update-seen.json"); s.path != path {
		s.path, s.images = path, readSeenImages(path)
	}

	image, known := s.images[digest]
	if known && now.Sub(image.Last) < 24*time.Hour {
		return image.First
	}
	if !known {
		image.First = now
	}
	image.Last = now
	s.images[digest] = image
	maps.DeleteFunc(s.images, func(_ string, i seenImage) bool { return now.Sub(i.Last) > forgetSeenAfter })

	// On failure the wait still counts in memory, until the next restart.
	if err := utils.WriteFile(s.path, func(w io.Writer) error { return json.NewEncoder(w).Encode(s.images) }); err != nil {
		log.Warn().Err(err).Msg("auto update: could not save when an image was first seen")
	}
	return image.First
}

func readSeenImages(path string) map[string]seenImage {
	images := map[string]seenImage{}
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &images)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Warn().Err(err).Msg("auto update: could not read when images were first seen, their waits start again")
	}
	if err != nil || images == nil {
		return map[string]seenImage{}
	}
	return images
}
