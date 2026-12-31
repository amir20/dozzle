package docker

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/amir20/dozzle/internal/container"
	"github.com/moby/moby/api/pkg/stdcopy"
)

type StdType int

const (
	stdout StdType = iota
	stderr
)

type LogReader struct {
	reader *bufio.Reader
	tty    bool
	pool   *sync.Pool
	// reopen returns the stream to go on with after this one ended, given the time of
	// the last whole line, or nil when the log is over. Nil never reopens.
	reopen func(last time.Time) io.Reader
	// after drops lines up to and including this time in a reopened stream, because
	// the daemon's since includes the line written at that time.
	after time.Time
	// last is when the newest whole line was written.
	last time.Time
	// partial is the start of a line per stream (stdout, stderr). Docker splits a
	// long line into frames, and frames of the other stream can come in between.
	partial      [2]string
	perFrameTime bool
	// daemonError is whether the last frame was an error of the daemon, not a log.
	daemonError bool
	// err is why the log ended, kept until every partial line is returned.
	err error
}

func NewLogReader(r io.Reader, tty bool) *LogReader {
	return &LogReader{
		reader: bufio.NewReader(r),
		tty:    tty,
		pool: &sync.Pool{
			New: func() any {
				return bytes.NewBuffer(make([]byte, 0, 4096))
			},
		},
	}
}

func (d *LogReader) Read() (string, container.StdType, error) {
	if d.err != nil {
		return d.takePartial()
	}
	for {
		message, std, err := d.readLine()
		if err != nil {
			if d.reopen != nil {
				if next := d.reopen(d.last); next != nil {
					// A line cut short by the drop comes again, whole, unless the other
					// stream wrote a whole line after it started.
					d.reader, d.after, d.partial = bufio.NewReader(next), d.last, [2]string{}
					continue
				}
			}
			d.err = err
			return d.takePartial()
		}
		stamp, _, _ := strings.Cut(message, " ")
		at, err := time.Parse(time.RFC3339Nano, stamp)
		// Without a time it is an error from the daemon, not a line of the log.
		if !d.after.IsZero() && (err != nil || !at.After(d.after)) {
			continue
		}
		if err == nil {
			d.after = time.Time{}
			// A long line can end after a newer line of the other stream.
			if at.After(d.last) {
				d.last = at
			}
		}
		return message, std, nil
	}
}

// readLine returns the next whole line of either stream. On an error, what was
// read of a line stays in partial.
func (d *LogReader) readLine() (string, container.StdType, error) {
	// The first frame after a restart may already be a whole line.
	for stream, line := range d.partial {
		if strings.HasSuffix(line, "\n") {
			d.partial[stream] = ""
			return container.TruncateLogLine(line), stdTypes[stream], nil
		}
	}
	for {
		message, stream, err := d.readEvent()
		if partial := d.partial[stream]; partial != "" && message != "" {
			stamp, after, _ := strings.Cut(message, " ")
			// Docker repeats the timestamp for all frames of one line. A new one means the
			// previous run ended without a newline. Keep the new frame intact.
			previous, _, _ := strings.Cut(partial, " ")
			if !d.perFrameTime && err == nil && stamp != previous {
				d.partial[stream] = message
				return container.TruncateLogLine(partial), stdTypes[stream], nil
			}
			// Past the cap, stop growing but keep draining frames to the newline,
			// so the next line still starts at its beginning.
			if len(partial) >= container.MaxLogLineBytes {
				after = after[len(strings.TrimSuffix(after, "\n")):]
			}
			message = partial + after
		}
		if err == nil && strings.HasSuffix(message, "\n") {
			d.partial[stream] = ""
			return container.TruncateLogLine(message), stdTypes[stream], nil
		}
		if message != "" {
			d.partial[stream] = message
		}
		if err != nil {
			return "", stdTypes[stream], err
		}
	}
}

var stdTypes = [2]container.StdType{stdout: container.STDOUT, stderr: container.STDERR}

// takePartial returns the lines that had no newline when the log ended, such as a
// container's last write before exiting. The last one comes with the error: the
// event generator emits the message before handling it.
func (d *LogReader) takePartial() (string, container.StdType, error) {
	for stream, message := range d.partial {
		if message == "" {
			continue
		}
		d.partial[stream] = ""
		if d.partial != [2]string{} {
			return container.TruncateLogLine(message), stdTypes[stream], nil
		}
		return container.TruncateLogLine(message), stdTypes[stream], d.err
	}
	return "", container.STDOUT, d.err
}

// copyLines writes the log to w as it is, without the frames: every line whole and
// with one timestamp. Read clips a line at container.MaxLogLineBytes. This keeps all
// of it, and only past that size can the other stream still end up inside a line.
func (d *LogReader) copyLines(w io.Writer) error {
	out := bufio.NewWriterSize(w, 32*1024)
	var open [2]string // the time of each stream's unfinished line
	for {
		message, stream, err := d.readEvent()
		if d.daemonError {
			message, err = "", fmt.Errorf("error from daemon in stream: %s", message)
		}
		if message != "" {
			// Every frame of a line repeats its time. Another time is a new line, after
			// a container that exited without a newline was started again.
			stamp, rest, _ := strings.Cut(message, " ")
			if stamp == open[stream] {
				message = rest
			}
			open[stream] = stamp
			if strings.HasSuffix(message, "\n") {
				open[stream] = ""
			}
			message = d.partial[stream] + message
			d.partial[stream] = ""
			if open[stream] != "" && len(message) < container.MaxLogLineBytes {
				d.partial[stream] = message
			} else if _, err := out.WriteString(message); err != nil {
				return err
			}
		}
		if err != nil {
			for _, partial := range d.partial {
				out.WriteString(partial) // Flush returns the error
			}
			if err == io.EOF {
				err = nil
			}
			return errors.Join(err, out.Flush())
		}
	}
}

func (d *LogReader) readEvent() (string, StdType, error) {
	header := []byte{0, 0, 0, 0, 0, 0, 0, 0}
	buffer := d.pool.Get().(*bytes.Buffer)
	buffer.Reset()
	defer d.pool.Put(buffer)

	var streamType StdType = stdout

	if d.tty {
		message, err := container.ReadLogLine(d.reader)
		return message, streamType, err
	} else {
		_, err := io.ReadFull(d.reader, header)
		if err != nil {
			return "", streamType, err
		}

		d.daemonError = header[0] == byte(stdcopy.Systemerr)
		switch header[0] {
		case 1:
			streamType = stdout
		case 2:
			streamType = stderr
		}

		count := binary.BigEndian.Uint32(header[4:])
		if count == 0 {
			return "", streamType, nil
		}

		_, err = io.CopyN(buffer, d.reader, int64(count))
		if err != nil {
			return "", streamType, err
		}
		return buffer.String(), streamType, nil
	}
}
