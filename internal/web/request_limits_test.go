package web

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/amir20/dozzle/internal/auth"
	"github.com/amir20/dozzle/internal/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// goneWriter is a browser that closed the connection before the page was written.
type goneWriter struct{ *httptest.ResponseRecorder }

func (goneWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

// Used to exit the process, which fails this whole package.
func Test_index_survives_a_closed_connection(t *testing.T) {
	h := createHandler(nil, fstest.MapFS{"index.html": {Data: []byte("{{ marshal .Config }}")}},
		Config{Base: "/", Authorization: Authorization{Provider: NONE}})
	h.ServeHTTP(goneWriter{httptest.NewRecorder()}, httptest.NewRequest(http.MethodGet, "/", nil))
}

type countingReader struct {
	io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.n += n
	return n, err
}

func Test_createToken_does_not_read_a_huge_body(t *testing.T) {
	head := "--zz\r\nContent-Disposition: form-data; name=\"a\"; filename=\"a\"\r\n\r\n"
	body := &countingReader{Reader: io.MultiReader(strings.NewReader(head), io.LimitReader(zeros{}, 8<<20))}
	h := &handler{config: &Config{Authorization: Authorization{Provider: SIMPLE, Authorizer: auth.NewSimpleAuth(auth.UserDatabase{}, time.Hour, []byte("secret"))}}}

	req := httptest.NewRequest(http.MethodPost, "/api/token", body)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=zz")
	rr := httptest.NewRecorder()
	h.createToken(rr, req)

	assert.Equal(t, http.StatusUnauthorized, rr.Code)
	assert.Less(t, body.n, 1<<20)
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func Test_parseContainerRefs_drops_repeats(t *testing.T) {
	refs, err := parseContainerRefs([]string{"h/b", "h/a", "h/b", "h/a"})
	require.NoError(t, err)
	assert.Equal(t, []containerRef{{"h", "b"}, {"h", "a"}}, refs)
}

// emptyLogClient has no lines in any window, and fails once it was read too often.
type emptyLogClient struct {
	container.ClientService
	reads int
}

func (c *emptyLogClient) LogsBetweenDates(context.Context, container.Container, time.Time, time.Time, container.StdType) (<-chan *container.LogEvent, error) {
	if c.reads++; c.reads > 100 {
		return nil, errors.New("still reading")
	}
	ch := make(chan *container.LogEvent)
	close(ch)
	return ch, nil
}

func Test_fetchWindowedLogs_far_future_dates_end(t *testing.T) {
	service := container.NewContainerService(&emptyLogClient{}, container.Container{Created: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	win := fetchWindow{
		from: time.Date(2500, 1, 1, 0, 0, 0, 0, time.UTC), to: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC),
		size: 1, minimum: 1, maxStart: math.MaxInt,
	}
	_, err := fetchWindowedLogs(context.Background(), service, win, logFilter{}, container.STDOUT)
	require.NoError(t, err)
}
