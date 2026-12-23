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
	// last is when the newest whole line was written.
	last time.Time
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
				if next := r.reopen(r.last); next != nil {
					// A line cut short by the drop comes again, whole.
					r.reader, r.after = bufio.NewReader(next), r.last
					continue
				}
			}
			return container.TruncateLogLine(line), container.STDOUT, err
		}
		stamp, _, _ := strings.Cut(line, " ")
		at, err := time.Parse(time.RFC3339Nano, stamp)
		// Without a time it is an error from the kubelet, the same after every reopen.
		if !r.after.IsZero() && (err != nil || !at.After(r.after)) {
			continue
		}
		if err == nil {
			r.last, r.after = at, time.Time{}
		}
		return container.TruncateLogLine(line), container.STDOUT, nil
	}
}
