package container

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

// After a daemon restart the store can hold a bare list entry, with no start time, until
// an inspect works again. That is not another run, and ending the stream over it would
// silence log alerts until the container restarts.
func TestLogReopener_MissingStartTimeIsNotAnotherRun(t *testing.T) {
	started := time.Unix(1_700_000_000, 0)
	listed := Container{State: "running"}
	inspected := Container{State: "running", StartedAt: started, FullyLoaded: true}
	restarted := Container{State: "running", StartedAt: started.Add(time.Minute), FullyLoaded: true}

	for name, tc := range map[string]struct {
		streamed, stored, current Container
		reopens                   bool
	}{
		"inspect fails after the drop":  {streamed: inspected, stored: listed, current: inspected, reopens: true},
		"inspect failed before the run": {streamed: listed, stored: inspected, current: inspected, reopens: true},
		"restarted behind a list entry": {streamed: inspected, stored: listed, current: restarted},
		"restarted after a bare start":  {streamed: listed, stored: inspected, current: restarted},
	} {
		t.Run(name, func(t *testing.T) {
			inspects := 0
			r := LogReopener{
				Container: tc.streamed,
				Wait:      time.Millisecond,
				Stored:    func(context.Context) (Container, error) { return tc.stored, nil },
				Current: func(context.Context) (Container, error) {
					if inspects++; inspects == 1 {
						return Container{}, errors.New("daemon busy")
					}
					return tc.current, nil
				},
				Open: func(context.Context, time.Time) (io.ReadCloser, error) {
					return io.NopCloser(strings.NewReader("")), nil
				},
			}
			r.Opened()
			assert.Equal(t, tc.reopens, r.Reopen(t.Context(), started) != nil)
		})
	}
}

// Looking up a bare list entry inspects it, so while that fails the reopener must not
// look at its usual rate and flood a daemon that is already struggling.
func TestLogReopener_FailingInspectsAreNotHammered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		looks := 0
		r := LogReopener{
			Container: Container{State: "running", StartedAt: time.Now(), FullyLoaded: true},
			Wait:      ReopenWait,
			Stored: func(context.Context) (Container, error) {
				looks++
				return Container{State: "running"}, nil
			},
			Current: func(context.Context) (Container, error) { return Container{}, errors.New("daemon busy") },
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		r.Opened()
		assert.Nil(t, r.Reopen(ctx, time.Now()))
		assert.LessOrEqual(t, looks, 30, "about one every 3 seconds")
	})
}
