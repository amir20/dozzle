package container

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type queuedEvents chan *ExecEvent

func (q queuedEvents) ReadEvent() (*ExecEvent, error) {
	if e, ok := <-q; ok {
		return e, nil
	}
	return nil, io.EOF
}

// Closing the browser tab ends the event stream: what was typed still arrives, the
// container's side is closed, and its context ends so nothing is left attached.
func TestRunSessionEndsWithTheBrowser(t *testing.T) {
	events := make(queuedEvents, 2)
	events <- &ExecEvent{Type: "resize", Width: 80, Height: 24}
	events <- &ExecEvent{Type: "userinput", Data: "ls\n"}
	close(events)

	var session context.Context
	var size [2]uint
	var out bytes.Buffer
	err := RunSession(t.Context(), func(ctx context.Context) (*ExecSession, error) {
		session = ctx
		// The container echoes its input.
		r, w := io.Pipe()
		return &ExecSession{Reader: r, Writer: w, Resize: func(w, h uint) error { size = [2]uint{w, h}; return nil }}, nil
	}, events, CopyRaw(&out))

	require.NoError(t, err)
	assert.Equal(t, "ls\n", out.String())
	assert.Equal(t, [2]uint{80, 24}, size)
	assert.Error(t, session.Err())
}
