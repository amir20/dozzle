package web

import (
	"bytes"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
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

// lockedRecorder lets a test read what a stream has written while the handler
// is still writing it.
type lockedRecorder struct {
	*httptest.ResponseRecorder
	mu sync.Mutex
}

func newLockedRecorder() *lockedRecorder {
	return &lockedRecorder{ResponseRecorder: httptest.NewRecorder()}
}

func (r *lockedRecorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ResponseRecorder.Write(p)
}

func (r *lockedRecorder) Flush() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ResponseRecorder.Flush()
}

func (r *lockedRecorder) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Body.String()
}

// waitForInitialEvents waits for auto-prune, the last event streamEvents writes
// before its loop, so everything it sends on connect is in.
func waitForInitialEvents(t *testing.T, rr *lockedRecorder) {
	t.Helper()
	require.Eventually(t, func() bool { return strings.Contains(rr.String(), "event: auto-prune") }, 5*time.Second, 5*time.Millisecond)
}
