package container

import (
	"context"
	"io"
	"time"

	"github.com/rs/zerolog/log"
)

// ReopenWait is how long a container has to still be running after its log stream ends
// before the stream counts as dropped. A container that exited can read as running
// until its die event, or the kubelet's report, arrives.
const ReopenWait = 3 * time.Second

// LogReopener opens the log follow of one run of a container again when it ends while
// the run goes on. The daemon, the kubelet or a proxy in between can drop a follow at
// any time, and nothing would announce the container again.
type LogReopener struct {
	Container Container
	// Wait is the first wait before a reopen, normally ReopenWait. It doubles up to 30s.
	Wait time.Duration
	// Stored looks the container up in the store.
	Stored func(ctx context.Context) (Container, error)
	// Current asks the engine for it.
	Current func(ctx context.Context) (Container, error)
	// Open follows the log again, from the last line read. Zero when there was none.
	Open func(ctx context.Context, last time.Time) (io.ReadCloser, error)

	next    time.Duration
	reached time.Time
	opened  time.Time
}

// Opened records that the first stream is open.
func (r *LogReopener) Opened() {
	r.next, r.opened = r.Wait, time.Now()
}

// Reopen returns the stream to go on with, or nil when the run is over or ctx is done.
func (r *LogReopener) Reopen(ctx context.Context, last time.Time) io.ReadCloser {
	// A stream that ends at once with nothing new backs off like one that won't open.
	// One that was only quiet does not: a crash during the wait loses its last lines.
	if last.After(r.reached) || time.Since(r.opened) > time.Minute {
		r.next, r.reached = r.Wait, last
	}
	for r.stillRunning(ctx, r.next) {
		r.next = NextBackoff(r.next, 30*time.Second)
		// Asked for directly: after an outage the store can still show the old run,
		// and the logs would be the next one's.
		now, err := r.Current(ctx)
		if err == nil && !r.sameRun(now) {
			return nil
		}
		if err == nil {
			var reader io.ReadCloser
			if reader, err = r.Open(ctx, last); err == nil {
				r.opened = time.Now()
				return reader
			}
		}
		log.Debug().Err(err).Str("container", r.Container.Name).Msg("could not reopen log stream, retrying")
	}
	return nil
}

// sameRun takes a missing start time as unknown, not as another run: the store holds a
// bare list entry while the inspect after a daemon restart is failing.
func (r *LogReopener) sameRun(now Container) bool {
	return (now.State == "running" || now.State == "paused") &&
		(now.StartedAt.IsZero() || r.Container.StartedAt.IsZero() || now.StartedAt.Equal(r.Container.StartedAt))
}

// stillRunning waits out wait and reports whether the container is on the same run all
// along. It looks often, so that a restart's stop is reported before its start.
func (r *LogReopener) stillRunning(ctx context.Context, wait time.Duration) bool {
	for deadline := time.Now().Add(wait); ; {
		now, err := r.Stored(ctx)
		if r.Container.StartedAt.IsZero() {
			r.Container.StartedAt = now.StartedAt // so that a later run is told apart
		}
		if err != nil || !r.sameRun(now) {
			return false
		}
		if !time.Now().Before(deadline) {
			return true
		}
		look := 50 * time.Millisecond
		if now.StartedAt.IsZero() {
			look = ReopenWait // still a bare list entry, so every look is a failing inspect
		}
		if !SleepOrDone(ctx, min(look, wait)) {
			return false
		}
	}
}
