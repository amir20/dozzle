package notification

import (
	"hash/crc32"
	"io"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/amir20/dozzle/internal/utils"
	"github.com/rs/zerolog/log"
	"go.yaml.in/yaml/v4"
)

// DefaultVersionsPath is where a swarm node keeps its ConfigVersions.
const DefaultVersionsPath = "./data/config-versions.yml"

// ConfigKind is one of the two configs swarm nodes share.
type ConfigKind int

const (
	RulesConfig ConfigKind = iota
	CloudLinkConfig
)

// alwaysObey is the version a server outside a swarm sends: its agents have no
// other source to weigh it against. A swarm node applies it without taking a new
// version, since the server sends it on every reconnect and not only when
// something changed.
// shortcut: the other nodes can't tell it apart from the config they share, so
// they don't correct it until the next change. Mark it as local if people mix the
// two setups.
const alwaysObey int64 = -1

// maxUnversioned bounds the versions given to configs nobody has changed since
// versions exist. Real ones are nanoseconds, far above it.
const maxUnversioned int64 = 1 << 50

// unversioned is the version of a config saved before versions existed: newer
// than having none and older than any change since. Nodes that disagree when they
// upgrade settle on the file saved last, the content breaking a tie.
func unversioned(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 1
	}
	return max(info.ModTime().Unix(), 1)*1000 + int64(checksum(path)%1000)
}

// Unversioned reports whether nobody changed the config of this version since versions
// exist. There may be newer ones, which nodes not updated yet can't tell.
func Unversioned(version int64) bool {
	return version >= 0 && version <= maxUnversioned
}

// checksum is 0 for a file that is not there.
func checksum(path string) uint32 {
	content, _ := os.ReadFile(path)
	return crc32.ChecksumIEEE(content)
}

// ConfigVersions says when a person last changed each config, in unix
// nanoseconds and 0 for never. They live in their own file because removing a
// config is a change too, and an unlink deletes cloud.yml.
type ConfigVersions struct {
	Rules     ConfigVersion `yaml:"rules"`
	CloudLink ConfigVersion `yaml:"cloudLink"`
	// UserRefSecret is what every node makes chat user references with, so a thread
	// is found again from any of them. It starts with when it was first shared, in
	// unix nanoseconds, and the oldest wins. It is here because it has to outlive the
	// link: people get their threads back after linking again. Never sent to Cloud.
	UserRefSecret string `yaml:"userRefSecret,omitempty"`
}

type ConfigVersion struct {
	Version int64 `yaml:"version"`
	// Sum is the config file as Dozzle last wrote it. A file that differs at
	// startup was edited by hand, which is a change like any other.
	Sum uint32 `yaml:"sum"`
	// Seen is the last change of each node that is in the rules. Not kept for the
	// Cloud link, where the newest one simply wins.
	Seen map[string]int64 `yaml:"seen,omitempty"`
}

func (v *ConfigVersions) of(kind ConfigKind) *ConfigVersion {
	if kind == CloudLinkConfig {
		return &v.CloudLink
	}
	return &v.Rules
}

// Version is what to send along with kind. A nil p is a server that never started
// notifications.
func (p *Persister) Version(kind ConfigKind) *int64 {
	v := alwaysObey
	if p != nil && p.VersionsPath != "" {
		v = p.held(kind)
	}
	return &v
}

// UserRefSecret is ConfigVersions.UserRefSecret, empty until somebody chats.
func (p *Persister) UserRefSecret() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.versions.UserRefSecret
}

// MergeUserRefSecret takes another node's secret when it is older than the one
// held, and reports whether the other node needs this one.
func (p *Persister) MergeUserRefSecret(theirs string) (send bool) {
	// Saved in the same file as the versions.
	p.applyMu.Lock()
	defer p.applyMu.Unlock()
	p.mu.Lock()
	mine := p.versions.UserRefSecret
	if theirs == "" || theirs == mine || (mine != "" && mine < theirs) {
		p.mu.Unlock()
		return mine != "" && mine != theirs
	}
	p.versions.UserRefSecret, p.savedVersions.UserRefSecret = theirs, theirs
	p.mu.Unlock()
	p.saveVersions()
	return false
}

// ReadRules runs read with the rules held still, and returns their version and
// ConfigVersion.Seen. A peer adds its own rules on top of what it is sent, so the
// three have to be of the same moment.
func (p *Persister) ReadRules(read func()) (version *int64, seen map[string]int64) {
	if p == nil {
		read()
		return p.Version(RulesConfig), nil
	}
	p.applyMu.Lock()
	defer p.applyMu.Unlock()
	read()
	return p.Version(RulesConfig), p.seen()
}

func (p *Persister) seen() map[string]int64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.versions.Rules.Seen
}

func (p *Persister) held(kind ConfigKind) int64 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.versions.of(kind).Version
}

// Change runs a change made on this node and marks kind as changed now. change
// reports whether it left anything changed, which a failed save still can.
// Broadcast after it returns, never inside: two nodes sending to each other
// from inside would both wait on applyMu.
func (p *Persister) Change(kind ConfigKind, change func() (bool, error)) error {
	p.applyMu.Lock()
	defer p.applyMu.Unlock()
	changed, err := change()
	if changed && p.VersionsPath != "" {
		if kind == RulesConfig {
			// An edit or a delete can be of something added just before, and names it by
			// an id that another node can have given to its own.
			p.added = nil
			p.setOwnVersion()
			return err
		}
		p.setVersion(kind, p.next(kind), nil)
	}
	return err
}

// addition is an add to the rules and the version it was first made in.
type addition struct {
	version int64
	at      time.Time
	add     func() (bool, error)
}

// keepAdditions is how long nodes have to hear of each other's rules. Much later, a
// rule missing from a peer's config is one somebody deleted.
const keepAdditions = 10 * time.Minute

// Add is Change for a new rule or destination. add runs again when another node
// changed the rules at the same time, see ApplyNewer.
func (p *Persister) Add(add func() (bool, error)) error {
	p.applyMu.Lock()
	defer p.applyMu.Unlock()
	changed, err := add()
	if changed && p.VersionsPath != "" {
		p.forgetOldAdditions()
		p.added = append(p.added, addition{p.setOwnVersion(), time.Now(), add})
	}
	return err
}

func (p *Persister) forgetOldAdditions() {
	p.added = slices.DeleteFunc(p.added, func(a addition) bool { return time.Since(a.at) > keepAdditions })
}

// setOwnVersion marks the rules as changed here, on top of what they had seen.
func (p *Persister) setOwnVersion() int64 {
	version := p.next(RulesConfig)
	p.setVersion(RulesConfig, version, p.withOwn(p.seen(), version))
	return version
}

func (p *Persister) withOwn(seen map[string]int64, version int64) map[string]int64 {
	own := maps.Clone(seen)
	if own == nil {
		own = map[string]int64{}
	}
	own[p.NodeID] = version
	return own
}

// next is now, or past what is held when this clock is behind the node that made
// the last change.
func (p *Persister) next(kind ConfigKind) int64 {
	return max(time.Now().UnixNano(), p.held(kind)+1)
}

// ApplyNewer runs apply when a peer's config is newer than what is held.
// applied reports that the other nodes should hear of it, stale that the peer
// holds an older config than this node.
//
// seen comes with rules only, see ConfigVersion. Rules added here after the entry
// of this node are missing from the peer's, so they are added again: two people
// adding a rule on two nodes at once keep both.
func (p *Persister) ApplyNewer(kind ConfigKind, version *int64, seen map[string]int64, empty bool, apply func() error) (applied, stale bool, err error) {
	p.applyMu.Lock()
	defer p.applyMu.Unlock()
	held := p.held(kind)

	switch {
	case version == nil:
		// A node not updated yet. Its config wins only over one nobody has changed
		// since versions exist, and having none never wins: a node that just joined
		// sends that too.
		if empty || held > maxUnversioned {
			return false, held > 0, nil
		}
	case *version != alwaysObey && *version <= held:
		return false, *version < held, nil
	}

	if err := apply(); err != nil {
		return false, false, err
	}
	switch {
	case version == nil:
		p.setVersion(kind, unversioned(p.path(kind)), nil)
	case *version == alwaysObey:
		p.setVersion(kind, held, nil)
		return false, false, nil
	default:
		p.setVersion(kind, *version, seen)
		if kind == RulesConfig {
			p.addAgain(seen)
		}
	}
	return true, false, nil
}

// addAgain runs with applyMu held, after a peer's rules took over. An addition keeps
// its first version: other nodes can hold copies with and without it, and that is
// how it is told which are which. It is remembered after a peer has it too, since
// the next copy can come from one that has not.
func (p *Persister) addAgain(seen map[string]int64) {
	// A peer from before Seen existed does not say what is missing.
	if len(seen) == 0 {
		return
	}
	p.forgetOldAdditions()
	last := int64(0)
	for _, a := range p.added {
		if a.version <= seen[p.NodeID] {
			continue
		}
		changed, err := a.add()
		if err != nil {
			log.Warn().Err(err).Msg("Could not add a rule again after another node changed the rules at the same time")
		}
		if changed {
			last = a.version
		}
	}
	if last > 0 {
		p.setVersion(RulesConfig, p.next(RulesConfig), p.withOwn(seen, last))
	}
}

func (p *Persister) path(kind ConfigKind) string {
	if kind == CloudLinkConfig {
		return p.CloudPath
	}
	return p.NotificationPath
}

// setVersion runs after the config was saved. When that failed, only memory gets
// the new version: the old file must come back after a restart as the old
// version, so a peer's copy replaces it.
func (p *Persister) setVersion(kind ConfigKind, version int64, seen map[string]int64) {
	v := ConfigVersion{Version: version, Sum: checksum(p.path(kind)), Seen: seen}
	p.mu.Lock()
	*p.versions.of(kind) = v
	saved := !p.saveFailed[kind]
	if saved {
		*p.savedVersions.of(kind) = v
	}
	p.mu.Unlock()
	if saved {
		p.saveVersions()
	}
}

func (p *Persister) noteSave(kind ConfigKind, err error) {
	p.mu.Lock()
	p.saveFailed[kind] = err != nil
	p.mu.Unlock()
}

// loadVersions runs after both configs were read. A config that was lost or
// could not be read has no version, so a peer's copy replaces it.
func (p *Persister) loadVersions() {
	if p.VersionsPath == "" {
		return
	}
	var v ConfigVersions
	if b, err := os.ReadFile(p.VersionsPath); err == nil {
		if err := yaml.Unmarshal(b, &v); err != nil {
			log.Warn().Err(err).Msg("Could not read config versions")
			v = ConfigVersions{}
		}
	} else if !os.IsNotExist(err) {
		log.Warn().Err(err).Msg("Could not open config versions")
	}

	hasRules := len(p.Manager.Subscriptions()) > 0 || p.Manager.dispatchers.Size() > 0
	p.mu.Lock()
	defer p.mu.Unlock()
	v.Rules = p.loadedVersion(RulesConfig, v.Rules, hasRules)
	v.CloudLink = p.loadedVersion(CloudLinkConfig, v.CloudLink, p.cloudConfig != nil)
	p.versions, p.savedVersions = v, v
}

func (p *Persister) loadedVersion(kind ConfigKind, v ConfigVersion, configured bool) ConfigVersion {
	path := p.path(kind)
	sum := checksum(path)
	info, err := os.Stat(path)
	switch {
	case p.loadFailed[kind] || (err != nil && v.Sum != 0):
		return ConfigVersion{}
	case v.Version == 0 && configured:
		v.Version = unversioned(path)
	case v.Version != 0 && v.Sum != sum:
		v.Version = max(v.Version+1, info.ModTime().UnixNano())
	}
	v.Sum = sum
	return v
}

func (p *Persister) saveVersions() {
	if err := ensureDir(p.VersionsPath); err != nil {
		log.Error().Err(err).Msg("Could not create data directory")
		return
	}
	if err := utils.WriteSecretFile(p.VersionsPath, func(w io.Writer) error {
		p.mu.RLock()
		b, err := yaml.Marshal(p.savedVersions)
		p.mu.RUnlock()
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	}); err != nil {
		log.Error().Err(err).Msg("Could not write config versions")
	}
}
