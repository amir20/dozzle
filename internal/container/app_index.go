package container

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

const (
	// About 1 MB on disk. The oldest ids go first.
	appIndexLimit = 10_000
	// Every write is the whole file, so containers that come and go share one a
	// minute. What is left is saved on the way out.
	appIndexSaveDelay = time.Minute
)

// AppIndex remembers which app each container id belonged to, so a link to a
// container that an update replaced can still find its app. It holds ids and app
// keys only: no logs, events or times.
type AppIndex struct {
	mu    sync.Mutex
	path  string
	limit int
	order []string // ids, oldest first
	apps  map[string]string
	dirty bool
}

type appIndexEntry struct {
	ID  string `json:"id"`
	App string `json:"app"`
}

// Apps is this process's index. It is empty until OpenAppIndex loads the saved one.
var Apps = OpenAppIndex("")

// OpenAppIndex reads the index saved at path. One that is missing or unreadable
// starts empty: only links to containers already gone are lost.
func OpenAppIndex(path string) *AppIndex {
	index := &AppIndex{path: path, limit: appIndexLimit, apps: map[string]string{}}
	if path == "" {
		return index
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Warn().Err(err).Msg("Could not read the saved app links")
		}
		return index
	}
	var entries []appIndexEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		log.Warn().Err(err).Msg("Could not read the saved app links")
		return index
	}
	for _, e := range entries {
		index.put(e.ID, e.App)
	}
	return index
}

func (i *AppIndex) put(id, app string) bool {
	old, known := i.apps[id]
	if known && old == app {
		return false
	}
	if !known {
		i.order = append(i.order, id)
	}
	i.apps[id] = app
	for len(i.order) > i.limit {
		delete(i.apps, i.order[0])
		i.order = i.order[1:]
	}
	return true
}

// Remember records the app of each container.
func (i *AppIndex) Remember(containers []Container) {
	i.mu.Lock()
	defer i.mu.Unlock()
	for _, c := range containers {
		if i.put(c.ID, AppKey(c)) {
			i.dirty = true
		}
	}
}

// Find is the app the container id belonged to.
func (i *AppIndex) Find(id string) (string, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	app, ok := i.apps[id]
	return app, ok
}

// Save writes the index if it changed since the last write.
func (i *AppIndex) Save() (err error) {
	i.mu.Lock()
	if !i.dirty || i.path == "" {
		i.mu.Unlock()
		return nil
	}
	entries := make([]appIndexEntry, len(i.order))
	for n, id := range i.order {
		entries[n] = appIndexEntry{ID: id, App: i.apps[id]}
	}
	i.dirty = false
	i.mu.Unlock()
	defer func() {
		if err != nil {
			i.mu.Lock()
			i.dirty = true
			i.mu.Unlock()
		}
	}()

	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(i.path), 0o755); err != nil {
		return err
	}
	// Renamed into place, so a stop halfway through keeps the last good file.
	tmp := i.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, i.path)
}

// Run saves the index as it changes, and once more when ctx ends.
func (i *AppIndex) Run(ctx context.Context) {
	ticker := time.NewTicker(appIndexSaveDelay)
	defer ticker.Stop()
	warned := false
	save := func() {
		if err := i.Save(); err != nil && !warned {
			warned = true
			log.Warn().Err(err).Msg("Could not save the app links; links to replaced containers last until restart")
		}
	}
	for {
		select {
		case <-ticker.C:
			save()
		case <-ctx.Done():
			save()
			return
		}
	}
}
