package utils

import (
	"bytes"
	"io"
	"os"
	"sync"

	"github.com/rs/zerolog/log"
)

// One lock for every path: saves are rare and small, and a per-path map would
// grow with every distinct profile username.
var writeMu sync.Mutex

// WriteFile renders the file into memory before touching disk, so a failing
// encoder never leaves a half-written file, then writes it in place and fsyncs.
// Saves, render included, are serialized so two of them can't interleave.
//
// It writes in place on purpose: a temp file plus rename would also
// survive power loss, but breaks single-file bind mounts, symlinks and umask.
func WriteFile(path string, write func(io.Writer) error) error {
	return writeFile(path, 0o666, write)
}

// WriteSecretFile is WriteFile for a file holding credentials: a new one is private
// to its owner, and one an older version left world-readable loses that. Group access
// stays, since only an operator would have set it.
func WriteSecretFile(path string, write func(io.Writer) error) error {
	if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o007 != 0 {
		if err := os.Chmod(path, info.Mode().Perm()&^0o007); err != nil {
			// Some bind mounts refuse chmod. The save itself still matters more.
			log.Warn().Err(err).Str("path", path).Msg("Could not make file private")
		}
	}
	return writeFile(path, 0o600, write)
}

func writeFile(path string, perm os.FileMode, write func(io.Writer) error) error {
	// Render under the lock too, or an older render could land after a newer one.
	writeMu.Lock()
	defer writeMu.Unlock()

	var buf bytes.Buffer
	if err := write(&buf); err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(buf.Bytes()); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
