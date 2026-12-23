package k8s

import (
	"bufio"
	"io"
	"strings"
	"time"

	"github.com/amir20/dozzle/internal/container"
)

type LogReader struct {
	reader *bufio.Reader
	// after drops lines up to and including this time, for a stream opened again:
	// sinceTime only has whole seconds.
	after time.Time
	// last is the timestamp in front of the newest line read.
	last string
}

func NewLogReader(reader io.ReadCloser) *LogReader {
	return &LogReader{
		reader: bufio.NewReader(reader),
	}
}

func (r *LogReader) Read() (string, container.StdType, error) {
	for {
		line, err := container.ReadLogLine(r.reader)
		stamp, _, stamped := strings.Cut(line, " ")
		if !r.after.IsZero() && stamped && err == nil {
			if at, parseErr := time.Parse(time.RFC3339Nano, stamp); parseErr == nil && !at.After(r.after) {
				continue
			}
			r.after = time.Time{}
		}
		if stamped {
			r.last = stamp
		}
		return container.TruncateLogLine(line), container.STDOUT, err
	}
}
