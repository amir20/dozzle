// Package config reads and writes /data/dozzle.yml, the settings the setup
// wizard saves. The file is read once at startup and sits under flags and env
// vars: a value set either of those ways always wins, so the file never
// silently fights what an operator wrote in their compose file.
package config

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"syscall"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/amir20/dozzle/internal/utils"
	"github.com/rs/zerolog/log"
	"go.yaml.in/yaml/v4"
)

// Path is relative to the working directory, like every other file under
// ./data, which is / inside the image.
const Path = "./data/dozzle.yml"

// File mirrors dozzle.yml. Pointers keep "not in the file" apart from "false".
type File struct {
	AuthProvider  *string `yaml:"authProvider,omitempty"`
	EnableActions *bool   `yaml:"enableActions,omitempty"`
	EnableShell   *bool   `yaml:"enableShell,omitempty"`
	// AutoUpdate is off, daily or weekly. Unlike the settings above it is read
	// again every minute, so changing it needs no restart.
	AutoUpdate *string `yaml:"autoUpdate,omitempty"`
	// AutoUpdateTime is "HH:MM" in the server's local time.
	AutoUpdateTime *string `yaml:"autoUpdateTime,omitempty"`
	// UpdateContainers is which containers the schedule updates besides
	// Dozzle: off, labelled or all. Absent is labelled. There is no flag or
	// env var for it. Read at every run.
	UpdateContainers *string `yaml:"updateContainers,omitempty"`
	// AutoUpdateDelay is how many days a newer image waits before the schedule
	// installs it. Absent is 0. Read at every run.
	AutoUpdateDelay *int `yaml:"autoUpdateDelay,omitempty"`
	// AutoPrune is off, daily or weekly, like AutoUpdate, and read at every
	// tick the same way. Which kinds run is in AutoPruneKinds. --auto-cleanup
	// wins over the schedule fields.
	AutoPrune *string `yaml:"autoPrune,omitempty"`
	// AutoPruneTime is "HH:MM" in the server's local time.
	AutoPruneTime *string `yaml:"autoPruneTime,omitempty"`
	// AutoPruneKinds picks what a scheduled clean up deletes on every host.
	// Volumes are never scheduled; the other kinds are on unless set to false.
	AutoPruneKinds *AutoPruneKinds `yaml:"autoPruneKinds,omitempty"`
	// RemoteAgents are agents added from the UI, in DOZZLE_REMOTE_AGENT's
	// endpoint form. Unlike the settings above they add to the flag or env var
	// instead of losing to it, and they connect live, so adding or removing one
	// needs no restart.
	RemoteAgents []string `yaml:"remoteAgents,omitempty"`
	// PrivateAgents are the RemoteAgents that authenticate with the hub's own
	// pair in agent_cert.pem instead of the one it was started with.
	PrivateAgents []string `yaml:"privateAgents,omitempty"`
	// SetupWindowStartedAt is when the no-login window opened. It is written
	// on a fresh install's first start, so no later start counts as fresh, and
	// again before the wizard restarts Dozzle, so the restart carries the
	// window forward instead of reopening it.
	SetupWindowStartedAt *time.Time `yaml:"setupWindowStartedAt,omitempty"`
}

const (
	AutoUpdateOff    = "off"
	AutoUpdateDaily  = "daily"
	AutoUpdateWeekly = "weekly"
	// DefaultAutoUpdateTime is quiet on most servers.
	DefaultAutoUpdateTime = "03:00"
	// DefaultAutoPruneTime is an hour after the update, so a clean up never
	// races a pull and deletes the images the update just replaced.
	DefaultAutoPruneTime = "04:00"
	// MaxAutoUpdateDelay is the longest AutoUpdateDelay, in days.
	MaxAutoUpdateDelay = 30
)

var defaultAutoPruneKinds = container.PruneOptions{Images: true, Containers: true, BuildCache: true}

// AutoPruneKinds is container.PruneOptions with a kind left out of dozzle.yml
// read as its default, so turning one off does not turn off the rest.
type AutoPruneKinds struct {
	container.PruneOptions `yaml:",inline"`
	// Unknown holds names that are no kind, so that saving another setting keeps them.
	Unknown map[string]any `yaml:",inline"`
}

func (k *AutoPruneKinds) UnmarshalYAML(node *yaml.Node) error {
	type plain AutoPruneKinds // without this method
	kinds := plain{PruneOptions: defaultAutoPruneKinds}
	if err := node.Decode(&kinds); err != nil {
		return err
	}
	*k = AutoPruneKinds(kinds)
	return nil
}

// ScheduledAutoPruneKinds is what a scheduled clean up deletes, or the default.
// Volumes are never part of a schedule. With a name it does not know it is nothing: a
// typo like "container: false" would delete what it was meant to keep.
func (f File) ScheduledAutoPruneKinds() container.PruneOptions {
	opts := defaultAutoPruneKinds
	if f.AutoPruneKinds != nil {
		if len(f.AutoPruneKinds.Unknown) > 0 {
			log.Warn().Interface("unknown", f.AutoPruneKinds.Unknown).Msg("unknown name in autoPruneKinds in dozzle.yml, the scheduled clean up deletes nothing until it is fixed")
			return container.PruneOptions{}
		}
		opts = f.AutoPruneKinds.PruneOptions
	}
	opts.Volumes = false
	return opts
}

var autoUpdateTimePattern = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// ValidAutoUpdateMode reports whether mode is off, daily or weekly.
func ValidAutoUpdateMode(mode string) bool {
	return mode == AutoUpdateOff || mode == AutoUpdateDaily || mode == AutoUpdateWeekly
}

// ValidAutoUpdateTime reports whether t is a 24h "HH:MM".
func ValidAutoUpdateTime(t string) bool {
	return autoUpdateTimePattern.MatchString(t)
}

// ValidAutoUpdateDelay reports whether days is a delay the schedule accepts.
func ValidAutoUpdateDelay(days int) bool {
	return days >= 0 && days <= MaxAutoUpdateDelay
}

var mu sync.Mutex

// FreshDataDir reports whether dir holds nothing from an earlier run: no
// profiles, users, notification rules or dozzle.yml. It has to be called
// before this process writes anything there. Dotfiles and lost+found are
// filesystem noise, not Dozzle state. A missing or unreadable dir is not fresh,
// so an error never opens anything up.
func FreshDataDir(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return errors.Is(err, os.ErrNotExist)
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == "lost+found" || name[0] == '.' {
			continue
		}
		return false
	}
	return true
}

// Load returns an empty File when the file does not exist yet.
func Load(path string) (File, error) {
	mu.Lock()
	defer mu.Unlock()
	return load(path)
}

func load(path string) (File, error) {
	var f File
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := yaml.Unmarshal(data, &f); err != nil {
		return f, err
	}
	return f, nil
}

// Update applies change to the current file and writes it back atomically, so
// a crash mid-write can never leave a half-written file that fails startup.
// A bind-mounted file is the exception, see below.
func Update(path string, change func(*File)) error {
	mu.Lock()
	defer mu.Unlock()

	f, err := load(path)
	if err != nil {
		return err
	}
	change(&f)

	data, err := yaml.Marshal(f)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".dozzle-*.yml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	err = os.Rename(tmp.Name(), path)
	// A single-file bind mount cannot be renamed over (EBUSY), so the file is
	// written in place instead, which is what every other file under ./data does.
	if errors.Is(err, syscall.EBUSY) {
		return utils.WriteFile(path, func(w io.Writer) error {
			_, err := w.Write(data)
			return err
		})
	}
	return err
}
