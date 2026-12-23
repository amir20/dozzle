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
	// reopen returns the stream to go on with after this one ended, given the time of
	// the last whole line, or nil when the log is over. Nil never reopens.
	reopen func(last time.Time) io.Reader
	// after drops lines up to and including this time in a reopened stream: sinceTime
	// only has whole seconds.
	after time.Time
	// last is the timestamp in front of the newest whole line.
	last string
}

func NewLogReader(reader io.Reader) *LogReader {
	return &LogReader{
		reader: bufio.NewReader(reader),
	}
}

func (r *LogReader) Read() (string, container.StdType, error) {
	for {
		line, err := container.ReadLogLine(r.reader)
		if err != nil {
			if r.reopen != nil {
				last, _ := time.Parse(time.RFC3339Nano, r.last)
				if next := r.reopen(last); next != nil {
					// A line cut short by the drop comes again, whole.
					r.reader, r.after = bufio.NewReader(next), last
					continue
				}
			}
			return container.TruncateLogLine(line), container.STDOUT, err
		}
		if stamp, _, ok := strings.Cut(line, " "); ok {
			if !r.after.IsZero() {
				if at, err := time.Parse(time.RFC3339Nano, stamp); err == nil && !at.After(r.after) {
					continue
				}
				r.after = time.Time{}
			}
			r.last = stamp
		}
		return container.TruncateLogLine(line), container.STDOUT, nil
	}
}
