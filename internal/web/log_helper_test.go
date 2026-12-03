package web

import (
	"bytes"
	"io"
	"os"
	"sync"
	"testing"
)

// testLogs is where the global logger writes in this package's tests, set in
// TestMain. Tests leave container stores running that log on their own, so
// replacing log.Logger later would race with them.
var testLogs = &logSwitch{out: os.Stderr}

type logSwitch struct {
	mu  sync.Mutex
	out io.Writer
}

func (s *logSwitch) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.out.Write(p)
}

func (s *logSwitch) set(out io.Writer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.out = out
}

// captureLogs collects everything logged until the test ends.
func captureLogs(t *testing.T) *lockedBuffer {
	t.Helper()
	buf := &lockedBuffer{}
	testLogs.set(buf)
	t.Cleanup(func() { testLogs.set(os.Stderr) })
	return buf
}

// lockedBuffer is written by the container store's goroutines as well as the
// handler's, so reads and writes share a lock.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
