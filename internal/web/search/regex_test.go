package search

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseRegexIgnoresCaseOfEscapes(t *testing.T) {
	tests := []struct {
		pattern string
		line    string
		want    bool
	}{
		{`timeout`, "Timeout after 5s", true},
		{`timeout\S*`, "Timeout after 5s", true},
		{`user\W\d+`, "User 42 logged in", true},
		{`\p{Lu}{3}`, "error", false},
		{`Timeout\S*`, "timeout after 5s", false},
		{`\\Users`, `c:\users`, false},
		{`error [[:upper:]]+`, "error ABC", true},
		{`error [[:upper:]]+`, "error abc", false},
		{`error [[:lower:]]+`, "error abc", true},
		{`error [[:lower:]]+`, "ERROR abc", false},
		{`error [[:^upper:]]+`, "error abc", true},
		{`\[\[:upper:\]\]`, "[[:UPPER:]]", true},
		{`\Q[[:upper:]]\E`, "[[:UPPER:]]", true},
	}
	for _, tt := range tests {
		t.Run(tt.pattern, func(t *testing.T) {
			re, err := ParseRegex(tt.pattern)
			require.NoError(t, err)
			assert.Equal(t, tt.want, re.MatchString(tt.line))
		})
	}
}
