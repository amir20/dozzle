package profile

import (
	"encoding/json"
	"errors"
	"io"
	"sync"

	"os"
	"path/filepath"

	"github.com/amir20/dozzle/internal/utils"
	"github.com/rs/zerolog/log"
)

const (
	profileFilename = "profile.json"
	DefaultUsername = "__default__"
)

// maxSavedAt is far more keys than Profile has.
const maxSavedAt = 100

var errTooManySavedAt = errors.New("too many keys in savedAt")
var errMissingProfileErr = errors.New("Profile file does not exist")

type Settings struct {
	Search            bool    `json:"search"`
	MenuWidth         float32 `json:"menuWidth"`
	SmallerScrollbars bool    `json:"smallerScrollbars"`
	ShowTimestamp     bool    `json:"showTimestamp"`
	ShowStd           bool    `json:"showStd"`
	ShowAllContainers bool    `json:"showAllContainers"`
	SoftWrap          bool    `json:"softWrap"`
	CollapseNav       bool    `json:"collapseNav"`
	CollapseRail      bool    `json:"collapseRail"`
	Size              string  `json:"size,omitempty"`
	Compact           bool    `json:"compact"`
	LightTheme        string  `json:"lightTheme,omitempty"`
	HourStyle         string  `json:"hourStyle,omitempty"`
	DateLocale        string  `json:"dateLocale,omitempty"`
	Locale            string  `json:"locale"`
	GroupContainers   string  `json:"groupContainers,omitempty"`
	// Pointer with omitempty so a profile written before this setting existed
	// stays silent instead of injecting a false that overrides the frontend's
	// default of true.
	HighlightErrors *bool `json:"highlightErrors,omitempty"`
	// Pointers for the same reason as HighlightErrors: an older profile must not
	// write a false over whatever the browser already has.
	ShowAppIcons         *bool `json:"showAppIcons,omitempty"`
	ShowImageUpdateAlert *bool `json:"showImageUpdateAlert,omitempty"`
	TerminalFontSize     int   `json:"terminalFontSize,omitempty"`
	// Pointers again: a user who unhid every column saves an empty list, and that
	// has to survive rather than fall back to the frontend's default hidden set.
	HiddenColumns *[]string `json:"hiddenColumns,omitempty"`
	MovingAverage *bool     `json:"movingAverage,omitempty"`
	ShowLogVolume *bool     `json:"showLogVolume,omitempty"`
	FoldRepeats   *bool     `json:"foldRepeats,omitempty"`
	LineStyle     string    `json:"lineStyle,omitempty"`
}

type Profile struct {
	Settings              *Settings `json:"settings,omitempty"`
	Pinned                []string  `json:"pinned"`
	VisibleKeys           []any     `json:"visibleKeys,omitempty"`
	ReleaseSeen           string    `json:"releaseSeen,omitempty"`
	CollapsedGroups       []string  `json:"collapsedGroups"`
	PinnedHosts           []string  `json:"pinnedHosts"`
	CollapsedHostGroups   []string  `json:"collapsedHostGroups"`
	DismissedImageUpdates []string  `json:"dismissedImageUpdates,omitempty"`
	DismissedLinkHint     bool      `json:"dismissedLinkHint,omitempty"`
	DismissedHomeAsk      bool      `json:"dismissedHomeAsk,omitempty"`
	SetupSeen             bool      `json:"setupSeen,omitempty"`
	CloudWelcomeShown     bool      `json:"cloudWelcomeShown,omitempty"`
	// Nanoseconds of the newest alert this user has opened the history for.
	// Follows them across browsers, because "have I looked at this" is about
	// the person and not the machine.
	LastSeenAlertTs int64 `json:"lastSeenAlertTs,omitempty"`
	// SavedAt is when a browser saved each of the keys above, in its milliseconds.
	// Swarm nodes each have their own profile, and it tells which one is behind.
	SavedAt map[string]int64 `json:"savedAt,omitempty"`
}

var dataPath string
var mux = &sync.Mutex{}
var errInvalidUsername = errors.New("invalid username: contains path separator or traversal")

func init() {
	path, err := filepath.Abs("./data")
	if err != nil {
		log.Fatal().Err(err).Msg("Unable to get absolute path")
		return
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.Mkdir(path, 0755); err != nil {
			log.Fatal().Err(err).Msg("Unable to create data directory")
			return
		}
	}
	dataPath = path
}

func safePath(username string) (string, error) {
	clean := filepath.Base(username)
	if clean != username || clean == "." || clean == ".." {
		return "", errInvalidUsername
	}
	return filepath.Join(dataPath, clean), nil
}

func UpdateFromReader(username string, reader io.Reader) error {
	// Read before locking: a client that sends its body slowly would otherwise
	// hold up every other user's save.
	body, err := io.ReadAll(reader)
	if err != nil {
		return err
	}

	mux.Lock()
	defer mux.Unlock()
	existingProfile, err := Load(username)
	if err != nil && err != errMissingProfileErr {
		log.Error().Err(err).Msg("Unable to load profile. Overwriting it.")
	}

	if err := json.Unmarshal(body, &existingProfile); err != nil {
		return err
	}

	// Keys add up over requests, and all of them go into every page.
	if len(existingProfile.SavedAt) > maxSavedAt {
		return errTooManySavedAt
	}

	return save(username, existingProfile)
}

func save(username string, profile Profile) error {
	path, err := safePath(username)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.Mkdir(path, 0755); err != nil {
			return err
		}
	}

	filePath := filepath.Join(path, profileFilename)
	data, err := json.MarshalIndent(profile, "", "  ")

	if err != nil {
		return err
	}

	if err := utils.WriteFile(filePath, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	}); err != nil {
		return err
	}

	log.Debug().Str("path", filePath).Msg("Profile saved")

	return nil
}

func Load(username string) (Profile, error) {
	path, err := safePath(username)
	if err != nil {
		return Profile{}, err
	}
	profilePath := filepath.Join(path, profileFilename)

	if _, err := os.Stat(profilePath); os.IsNotExist(err) {
		return Profile{}, errMissingProfileErr
	}

	f, err := os.Open(profilePath)
	if err != nil {
		return Profile{}, err
	}
	defer f.Close()

	var profile Profile
	if err := json.NewDecoder(f).Decode(&profile); err != nil {
		return Profile{}, err
	}

	if profile.Pinned == nil {
		profile.Pinned = []string{}
	}

	return profile, nil
}
