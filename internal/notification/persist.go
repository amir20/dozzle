package notification

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/amir20/dozzle/internal/notification/dispatcher"
	"github.com/amir20/dozzle/internal/utils"
	"github.com/rs/zerolog/log"
)

const (
	DefaultNotificationConfigPath = "./data/notifications.yml"
	DefaultCloudConfigPath        = "./data/cloud.yml"
)

// Persister loads and saves notification and cloud configs, applying cloud
// configs to the underlying Manager. Safe for concurrent use.
type Persister struct {
	Manager          *Manager
	NotificationPath string
	CloudPath        string
	// VersionsPath turns on ConfigVersions. Set in swarm mode only.
	VersionsPath string

	mu          sync.RWMutex
	cloudConfig *CloudConfig
	versions    ConfigVersions
	// savedVersions is what the files on disk hold, behind versions after a failed save.
	savedVersions ConfigVersions
	// Per ConfigKind.
	saveFailed, loadFailed [2]bool
	// applyMu makes a change and its version one step, whether it was made here or
	// came from a peer.
	applyMu sync.Mutex
}

// Load reads notification and cloud configs from disk and applies them to the
// manager. Missing files are ignored; parse errors are logged and skipped.
func (p *Persister) Load() {
	defer p.loadVersions()

	if file, err := os.Open(p.NotificationPath); err == nil {
		defer file.Close()
		if err := p.Manager.LoadConfig(file); err != nil {
			p.loadFailed[RulesConfig] = true
			log.Warn().Err(err).Msg("Could not load notification config")
		} else {
			log.Debug().Str("path", p.NotificationPath).Msg("Loaded notification config")
		}
	} else if !os.IsNotExist(err) {
		p.loadFailed[RulesConfig] = true
		log.Warn().Err(err).Msg("Could not open notification config")
	}

	if file, err := os.Open(p.CloudPath); err == nil {
		defer file.Close()
		cc, err := LoadCloudConfig(file)
		if err != nil {
			p.loadFailed[CloudLinkConfig] = true
			log.Warn().Err(err).Msg("Could not load cloud config")
			return
		}
		p.mu.Lock()
		p.cloudConfig = &cc
		p.mu.Unlock()
		p.applyCloudDispatcher(&cc)
		log.Debug().Str("path", p.CloudPath).Msg("Loaded cloud config")
	} else if !errors.Is(err, os.ErrNotExist) {
		p.loadFailed[CloudLinkConfig] = true
		log.Warn().Err(err).Msg("Could not open cloud config")
	}
}

// ErrSave wraps every SaveNotifications failure, so a handler can tell a disk
// problem (500) from a rejected rule (400).
var ErrSave = errors.New("could not save notification config")

// SaveNotifications writes the manager's current notification config to disk.
func (p *Persister) SaveNotifications() (err error) {
	start := time.Now()
	defer func() { p.noteSave(RulesConfig, err) }()
	defer func() { log.Debug().Dur("took", time.Since(start)).Msg("Wrote notification config") }()

	if err := ensureDir(p.NotificationPath); err != nil {
		log.Error().Err(err).Msg("Could not create data directory")
		return fmt.Errorf("%w: %w", ErrSave, err)
	}
	if err := utils.WriteFile(p.NotificationPath, p.Manager.WriteConfig); err != nil {
		log.Error().Err(err).Msg("Could not write notification config")
		return fmt.Errorf("%w: %w", ErrSave, err)
	}
	return nil
}

// SaveCloud writes the current cloud config to disk. No-op when unset.
func (p *Persister) SaveCloud() {
	p.mu.RLock()
	cc := p.cloudConfig
	p.mu.RUnlock()

	if cc == nil {
		return
	}

	var err error
	defer func() { p.noteSave(CloudLinkConfig, err) }()
	if err = ensureDir(p.CloudPath); err != nil {
		log.Error().Err(err).Msg("Could not create data directory")
		return
	}
	if err = utils.WriteSecretFile(p.CloudPath, func(w io.Writer) error {
		return WriteCloudConfig(w, *cc)
	}); err != nil {
		log.Error().Err(err).Msg("Could not write cloud config")
	}
}

// CloudConfig returns the current cloud config, or nil if unset.
func (p *Persister) CloudConfig() *CloudConfig {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.cloudConfig
}

// SetCloudConfig stores the cloud config, updates the cloud dispatcher, and
// persists the config to disk. The secret for chat references outlives a new key,
// or linking again would lose everyone's history.
func (p *Persister) SetCloudConfig(cc *CloudConfig) {
	p.mu.Lock()
	if cc != nil && cc.UserRefSecret == "" && p.cloudConfig != nil {
		cc.UserRefSecret = p.cloudConfig.UserRefSecret
	}
	p.cloudConfig = cc
	p.mu.Unlock()
	p.applyCloudDispatcher(cc)
	p.SaveCloud()
}

// SetCloudStreamLogs updates the StreamLogs flag on the current cloud config
// and persists it. No-op when no cloud config is set.
func (p *Persister) SetCloudStreamLogs(enabled bool) {
	p.mu.Lock()
	if p.cloudConfig == nil {
		p.mu.Unlock()
		return
	}
	v := enabled
	p.cloudConfig.StreamLogs = &v
	p.mu.Unlock()
	p.SaveCloud()
}

// MergeUserRefSecret takes another node's CloudConfig.UserRefSecret when it is
// older than the one held, and reports whether the other node needs this one. It
// goes by its own age and not by the version of the link, which a node from before
// it existed can hold without it. No-op when nothing is linked.
func (p *Persister) MergeUserRefSecret(theirs string) (send bool) {
	p.applyMu.Lock()
	defer p.applyMu.Unlock()
	p.mu.Lock()
	if p.cloudConfig == nil {
		p.mu.Unlock()
		return false
	}
	mine := p.cloudConfig.UserRefSecret
	if theirs == "" || theirs == mine || (mine != "" && mine < theirs) {
		p.mu.Unlock()
		return mine != "" && mine != theirs
	}
	cc := *p.cloudConfig
	cc.UserRefSecret = theirs
	p.cloudConfig = &cc
	p.mu.Unlock()
	p.SaveCloud()
	// Or the file looks edited by hand after a restart.
	p.setVersion(CloudLinkConfig, p.held(CloudLinkConfig))
	return false
}

// RemoveCloudConfig clears the cloud config, clears the cloud dispatcher, and
// removes the cloud config file from disk.
func (p *Persister) RemoveCloudConfig() {
	p.mu.Lock()
	p.cloudConfig = nil
	p.mu.Unlock()
	p.Manager.ClearCloudDispatcher()
	err := os.Remove(p.CloudPath)
	if os.IsNotExist(err) {
		err = nil
	}
	if err != nil {
		log.Error().Err(err).Msg("Could not remove cloud config file")
	}
	p.noteSave(CloudLinkConfig, err)
}

func (p *Persister) applyCloudDispatcher(cc *CloudConfig) {
	if cc == nil {
		return
	}
	d, err := dispatcher.NewCloudDispatcher("Dozzle Cloud", cc.APIKey, cc.Prefix, cc.ExpiresAt)
	if err != nil {
		log.Error().Err(err).Msg("Could not create cloud dispatcher from config")
		return
	}
	p.Manager.SetCloudDispatcher(d)
}

func ensureDir(path string) error {
	return os.MkdirAll(filepath.Dir(path), 0755)
}
