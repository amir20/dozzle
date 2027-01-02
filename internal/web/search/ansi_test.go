package search

import (
	"testing"

	"github.com/amir20/dozzle/internal/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Color codes are not text. A search must not match or mark them, and must find
// what they split.
func TestSearchIgnoresColorCodes(t *testing.T) {
	tests := []struct {
		name   string
		search string
		line   string
		want   string // empty when the line does not match
	}{
		{"letter of a code", "m", "\x1b[32mINF\x1b[0m starting", ""},
		{"digits of a code", "31", "\x1b[31mERROR\x1b[0m: took 310 ms", "\x1b[31mERROR\x1b[0m: took <mark>31</mark>0 ms"},
		{"inside one color", "err", "\x1b[31mERROR\x1b[0m: refused", "\x1b[31m<mark>ERR</mark>OR\x1b[0m: refused"},
		{"across a reset", "inf starting", "\x1b[32mINF\x1b[0m starting up", "\x1b[32m<mark>INF</mark>\x1b[0m<mark> starting</mark> up"},
		{"across two codes in a row", "a b", "\x1b[1ma\x1b[0m\x1b[2m b\x1b[0m", "\x1b[1m<mark>a</mark>\x1b[0m\x1b[2m<mark> b</mark>\x1b[0m"},
		{"start of the line", "^get", "\x1b[36mGET\x1b[0m /", "\x1b[36m<mark>GET</mark>\x1b[0m /"},
		{"every match", "o", "\x1b[1mfoo\x1b[0m o", "\x1b[1mf<mark>o</mark><mark>o</mark>\x1b[0m <mark>o</mark>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			regex, err := ParseRegex(tt.search)
			require.NoError(t, err)
			single := &container.LogEvent{Message: tt.line}
			group := &container.LogEvent{Message: []container.LogFragment{{Message: tt.line}}}
			fields := &container.LogEvent{Message: container.Fields[string]{{Key: "msg", Value: tt.line}}}

			for _, event := range []*container.LogEvent{single, group, fields} {
				assert.Equal(t, tt.want != "", Search(regex, event))
				EscapeHTMLValues(event)
			}

			want := tt.want
			if want == "" {
				want = tt.line
			}
			assert.Equal(t, want, single.Message)
			assert.Equal(t, want, group.Message.([]container.LogFragment)[0].Message)
			assert.Equal(t, want, fields.Message.(container.Fields[string])[0].Value)
		})
	}
}

func TestSearchKeepsColoredTimestampHidden(t *testing.T) {
	const line = "\x1b[2m2026-09-13T22:28:56Z\x1b[0m ready"
	const prefix = len("\x1b[2m2026-09-13T22:28:56Z\x1b[0m ")

	for search, want := range map[string]int{"ready": prefix, "22:28": 0} {
		regex, err := ParseRegex(search)
		require.NoError(t, err)
		event := &container.LogEvent{Message: line, TimestampPrefix: prefix}
		assert.True(t, Search(regex, event))
		assert.Equal(t, want, event.TimestampPrefix)
	}
}
