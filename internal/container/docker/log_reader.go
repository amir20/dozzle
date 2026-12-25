package docker

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/amir20/dozzle/internal/container"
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
	for {
		message, std, err := d.readLine()
		if err != nil {
			if d.reopen != nil {
				if next := d.reopen(d.last); next != nil {
					// A line cut short by the drop comes again, whole.
					d.reader, d.after = bufio.NewReader(next), d.last
					continue
				}
			}
			return message, std, err
		}
		stamp, _, _ := strings.Cut(message, " ")
		at, err := time.Parse(time.RFC3339Nano, stamp)
		// Without a time it is an error from the daemon, not a line of the log.
		if !d.after.IsZero() && (err != nil || !at.After(d.after)) {
			continue
		}
		if err == nil {
			d.last, d.after = at, time.Time{}
		}
		return message, std, nil
	}
}

func (d *LogReader) readLine() (string, container.StdType, error) {
	message, stdType, err := d.readEvent()

	var std container.StdType
	switch stdType {
	case stdout:
		std = container.STDOUT
	case stderr:
		std = container.STDERR
	}

	// A final line without a trailing newline (e.g. a container's last write
	// before exiting) arrives together with EOF. Return the partial message
	// with the error instead of dropping it; the event generator emits the
	// message before handling the error.
	if err != nil {
		return container.TruncateLogLine(message), std, err
	}

	for !strings.HasSuffix(message, "\n") {
		tail, _, err := d.readEvent()
		if err != nil {
			return container.TruncateLogLine(message), std, err
		}

		_, after, _ := strings.Cut(tail, " ")
		// Past the cap, stop growing but keep draining frames to the newline,
		// so the next Read still starts at the beginning of a line.
		if len(message) < container.MaxLogLineBytes {
			message += after
		} else if strings.HasSuffix(after, "\n") {
			message += "\n"
		}
		if strings.HasSuffix(after, "\n") {
			break
		}
	}

	return container.TruncateLogLine(message), std, nil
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
