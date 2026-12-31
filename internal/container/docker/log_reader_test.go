package docker

import (
	"bytes"
	"encoding/binary"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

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

func TestRead_restartWithoutNewline(t *testing.T) {
	const before = "2026-12-25T10:00:00Z INFO stopping"
	const after = "2026-12-25T10:01:00Z "
	for _, test := range []struct {
		name   string
		frames []string
	}{
		{"whole", []string{after + "ERROR bind failed\n"}},
		{"split", []string{after + "ERROR bind ", after + "failed\n"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			buf := &bytes.Buffer{}
			writeFrame(buf, 1, before)
			for _, frame := range test.frames {
				writeFrame(buf, 1, frame)
			}
			writeFrame(buf, 2, after+"retrying\n")

			reader := NewLogReader(buf, false)
			for _, want := range []string{before, after + "ERROR bind failed\n", after + "retrying\n"} {
				message, _, err := reader.Read()
				require.NoError(t, err)
				require.Equal(t, want, message)
			}
			_, _, err := reader.Read()
			assert.ErrorIs(t, err, io.EOF)
		})
	}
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

// Docker splits a line over 16 KB into frames, and the other stream can write
// between them.
func TestRead_continuedFramesOfBothStreams(t *testing.T) {
	const stamp = "2020-05-13T18:55:37.772853839Z "
	buf := &bytes.Buffer{}
	writeFrame(buf, 1, stamp+`{"level":"info",`)
	writeFrame(buf, 2, stamp+"ERROR from stderr\n")
	writeFrame(buf, 2, stamp+"long stderr, ")
	writeFrame(buf, 1, stamp+`"msg":"x"}`+"\n")
	writeFrame(buf, 1, stamp+"stdout cut off")

	reader := NewLogReader(buf, false)
	for _, want := range []struct {
		message string
		std     container.StdType
		err     error
	}{
		{stamp + "ERROR from stderr\n", container.STDERR, nil},
		{stamp + `{"level":"info","msg":"x"}` + "\n", container.STDOUT, nil},
		{stamp + "stdout cut off", container.STDOUT, nil},
		{stamp + "long stderr, ", container.STDERR, io.EOF},
		{"", container.STDOUT, io.EOF},
	} {
		message, std, err := reader.Read()
		assert.Equal(t, want.message, message)
		assert.Equal(t, want.std, std)
		assert.Equal(t, want.err, err)
	}
}

func TestRead_reopenDoesNotRepeatALineThatEndedLate(t *testing.T) {
	const t1, t2 = "2020-05-13T18:55:37.100000000Z ", "2020-05-13T18:55:37.200000000Z "
	stream := func() *bytes.Buffer {
		buf := &bytes.Buffer{}
		writeFrame(buf, 1, t1+"long start, ")
		writeFrame(buf, 2, t2+"ERROR db down\n")
		writeFrame(buf, 1, t1+"long end\n") // every frame of a line has the time of the first
		return buf
	}
	reader := NewLogReader(stream(), false)
	var since []string
	reader.reopen = func(last time.Time) io.Reader {
		since = append(since, last.Format(time.RFC3339Nano))
		if len(since) > 2 {
			return nil
		}
		return stream()
	}

	var messages []string
	for {
		message, _, err := reader.Read()
		if message != "" {
			messages = append(messages, message)
		}
		if err != nil {
			break
		}
	}
	assert.Equal(t, []string{t2 + "ERROR db down\n", t1 + "long start, long end\n"}, messages)
	assert.Equal(t, []string{"2020-05-13T18:55:37.2Z", "2020-05-13T18:55:37.2Z", "2020-05-13T18:55:37.2Z"}, since)
}

func TestCopyLines(t *testing.T) {
	const stamp = "2020-05-13T18:55:37.772853839Z "
	const later = "2020-05-13T18:56:00.000000000Z "
	huge := strings.Repeat("a", container.MaxLogLineBytes)
	for _, test := range []struct {
		name   string
		frames []string // the first byte is the stream
		want   string
	}{
		{"whole lines", []string{"1" + stamp + "one\n", "2" + stamp + "two\n"}, stamp + "one\n" + stamp + "two\n"},
		{"a line in two frames", []string{"1" + stamp + `{"a":`, "1" + stamp + "1}\n"}, stamp + `{"a":1}` + "\n"},
		{
			"the other stream between two frames",
			[]string{"1" + stamp + `{"a":`, "2" + stamp + "ERROR\n", "1" + stamp + "1}\n"},
			stamp + "ERROR\n" + stamp + `{"a":1}` + "\n",
		},
		{"no newline at the end", []string{"1" + stamp + "one\n", "1" + stamp + "two"}, stamp + "one\n" + stamp + "two"},
		{
			"started again after an exit without a newline",
			[]string{"1" + stamp + "bye", "1" + later + "hello\n"},
			stamp + "bye" + later + "hello\n",
		},
		{"longer than the cap", []string{"1" + stamp + huge, "1" + stamp + huge, "1" + stamp + "end\n"}, stamp + huge + huge + "end\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			in, out := &bytes.Buffer{}, &strings.Builder{}
			for _, frame := range test.frames {
				writeFrame(in, frame[0]-'0', frame[1:])
			}
			assert.NoError(t, NewLogReader(in, false).copyLines(out))
			assert.True(t, test.want == out.String(), "got %d bytes, want %d", out.Len(), len(test.want))
		})
	}
}

func TestCopyLines_daemonErrorIsNotALogLine(t *testing.T) {
	const stamp = "2020-05-13T18:55:37.772853839Z "
	in, out := &bytes.Buffer{}, &strings.Builder{}
	writeFrame(in, 1, stamp+"one\n")
	writeFrame(in, 1, stamp+"cut ")
	writeFrame(in, 3, "Error grabbing logs: unexpected EOF\n")

	err := NewLogReader(in, false).copyLines(out)
	assert.ErrorContains(t, err, "Error grabbing logs: unexpected EOF")
	assert.Equal(t, stamp+"one\n"+stamp+"cut ", out.String())
}
