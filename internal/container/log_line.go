package container

import (
	"bufio"
	"bytes"
	"errors"
)

// ReadLogLine reads through the next newline, holding no more than about
// MaxLogLineBytes of it. The result still goes through TruncateLogLine.
func ReadLogLine(r *bufio.Reader) (string, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		// Past the cap, stop growing but keep draining to the newline, so the next
		// read still starts at the beginning of a line. Growing until past the cap, not
		// up to it, is what makes TruncateLogLine mark a line that lost its end.
		if len(line) <= MaxLogLineBytes {
			line = append(line, chunk...)
		} else if bytes.HasSuffix(chunk, []byte("\n")) {
			line = append(line, '\n')
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		// A final line without a trailing newline arrives together with EOF.
		// Return the partial line with the error instead of dropping it; the
		// event generator emits the message before handling the error.
		return string(line), err
	}
}
