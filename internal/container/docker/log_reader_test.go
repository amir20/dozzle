package docker

import (
	"bytes"
	"encoding/binary"
	"io"
	"runtime"
	"strings"
	"testing"

	"github.com/amir20/dozzle/internal/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeFrame(buf *bytes.Buffer, streamType byte, payload string) {
	header := make([]byte, 8)
	header[0] = streamType
	binary.BigEndian.PutUint32(header[4:], uint32(len(payload)))
	buf.Write(header)
	buf.WriteString(payload)
}

func TestRead_multiplexed(t *testing.T) {
	buf := &bytes.Buffer{}
	writeFrame(buf, 1, "2024-01-01T00:00:00.000000000Z out\n")
	writeFrame(buf, 2, "2024-01-01T00:00:01.000000000Z err\n")

	reader := NewLogReader(buf, false)

	message, std, err := reader.Read()
	require.NoError(t, err)
	assert.Equal(t, "2024-01-01T00:00:00.000000000Z out\n", message)
	assert.Equal(t, container.STDOUT, std)

	message, std, err = reader.Read()
	require.NoError(t, err)
	assert.Equal(t, "2024-01-01T00:00:01.000000000Z err\n", message)
	assert.Equal(t, container.STDERR, std)

	_, _, err = reader.Read()
	assert.Equal(t, io.EOF, err)
}

func TestRead_lastLineWithoutNewline(t *testing.T) {
	buf := &bytes.Buffer{}
	writeFrame(buf, 1, "2024-01-01T00:00:00.000000000Z first\n")
	writeFrame(buf, 1, "2024-01-01T00:00:01.000000000Z last line without newline")

	reader := NewLogReader(buf, false)

	message, _, err := reader.Read()
	require.NoError(t, err)
	assert.Equal(t, "2024-01-01T00:00:00.000000000Z first\n", message)

	message, std, err := reader.Read()
	assert.Equal(t, io.EOF, err)
	assert.Equal(t, container.STDOUT, std)
	assert.Equal(t, "2024-01-01T00:00:01.000000000Z last line without newline", message)
}

func TestRead_lastLineWithoutNewlineTTY(t *testing.T) {
	input := "2024-01-01T00:00:00.000000000Z first\n2024-01-01T00:00:01.000000000Z last line without newline"
	reader := NewLogReader(strings.NewReader(input), true)

	message, _, err := reader.Read()
	require.NoError(t, err)
	assert.Equal(t, "2024-01-01T00:00:00.000000000Z first\n", message)

	message, _, err = reader.Read()
	assert.Equal(t, io.EOF, err)
	assert.Equal(t, "2024-01-01T00:00:01.000000000Z last line without newline", message)
}

func TestRead_hugeLineIsCappedAndStaysFramed(t *testing.T) {
	const ts = "2024-01-01T00:00:00.000000000Z "
	chunk := strings.Repeat("a", 16*1024)
	buf := &bytes.Buffer{}
	// Well past the cap, the way Docker frames one long line.
	frames := container.MaxLogLineBytes/len(chunk) + 50
	for range frames {
		writeFrame(buf, 1, ts+chunk)
	}
	writeFrame(buf, 1, ts+"end\n")
	writeFrame(buf, 1, ts+"next\n")

	reader := NewLogReader(buf, false)

	message, _, err := reader.Read()
	require.NoError(t, err)
	assert.LessOrEqual(t, len(message), container.MaxLogLineBytes+len(container.LogTruncationSuffix)+1)
	assert.True(t, strings.HasSuffix(message, container.LogTruncationSuffix+"\n"))

	message, _, err = reader.Read()
	require.NoError(t, err)
	assert.Equal(t, ts+"next\n", message)
}

func TestRead_continuedFrames(t *testing.T) {
	buf := &bytes.Buffer{}
	writeFrame(buf, 1, "2024-01-01T00:00:00.000000000Z part one ")
	writeFrame(buf, 1, "2024-01-01T00:00:00.000000000Z and part two\n")

	reader := NewLogReader(buf, false)

	message, _, err := reader.Read()
	require.NoError(t, err)
	assert.Equal(t, "2024-01-01T00:00:00.000000000Z part one and part two\n", message)
}

type endless struct{ left int }

func (e *endless) Read(p []byte) (int, error) {
	if e.left <= 0 {
		return 0, io.EOF
	}
	n := min(len(p), e.left)
	for i := range n {
		p[i] = 'x'
	}
	e.left -= n
	return n, nil
}

// A TTY progress bar never prints a newline. Only the capped line may stay in memory.
func TestRead_ttyWithoutNewlineIsBounded(t *testing.T) {
	reader := NewLogReader(io.MultiReader(&endless{left: 64 << 20}, strings.NewReader("\nnext\n")), true)

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	message, _, err := reader.Read()
	runtime.ReadMemStats(&after)

	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(message, container.LogTruncationSuffix+"\n"))
	assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(16<<20))

	message, _, err = reader.Read()
	require.NoError(t, err)
	assert.Equal(t, "next\n", message)
}
