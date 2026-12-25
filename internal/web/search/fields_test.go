package search

import (
	"testing"

	"github.com/amir20/dozzle/internal/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Nested objects decode as container.Fields, so search and escaping must reach
// into them, and neither may reorder keys.
func TestNestedFieldsAreSearchedAndEscaped(t *testing.T) {
	fields, err := container.ParseFields([]byte(`{"z":"top","user":{"name":"<b>needle</b>","id":7},"a":1}`))
	require.NoError(t, err)
	event := &container.LogEvent{Type: container.LogTypeComplex, Message: fields}

	re, err := ParseRegex("needle")
	require.NoError(t, err)
	require.True(t, Search(re, event))

	EscapeHTMLValues(event)

	out, err := event.Message.(container.Fields[any]).MarshalJSON()
	require.NoError(t, err)
	assert.Equal(t, `{"z":"top","user":{"name":"&lt;b&gt;<mark>needle</mark>&lt;/b&gt;","id":7},"a":1}`, string(out))
}

func TestFieldsStringIsSearchedAndEscaped(t *testing.T) {
	event := &container.LogEvent{
		Type:    container.LogTypeComplex,
		Message: container.Fields[string]{{Key: "msg", Value: "<i>needle</i>"}, {Key: "level", Value: "info"}},
	}
	re, err := ParseRegex("needle")
	require.NoError(t, err)
	require.True(t, Search(re, event))
	EscapeHTMLValues(event)

	out, err := event.Message.(container.Fields[string]).MarshalJSON()
	require.NoError(t, err)
	assert.Equal(t, `{"msg":"&lt;i&gt;<mark>needle</mark>&lt;/i&gt;","level":"info"}`, string(out))
}

func TestNumberFieldIsMarked(t *testing.T) {
	fields, err := container.ParseFields([]byte(`{"status":404,"msg":"ok"}`))
	require.NoError(t, err)
	event := &container.LogEvent{Type: container.LogTypeComplex, Message: fields}
	re, err := ParseRegex("404")
	require.NoError(t, err)
	require.True(t, Search(re, event))
	status, _ := event.Message.(container.Fields[any]).Get("status")
	assert.Equal(t, MarkerStart+"404"+MarkerEnd, status)
}

// Objects inside arrays decode as Fields too, so search must reach into them
// the same way escaping already does. Without it a match inside an array
// element is missed and the whole line drops out of the results.
func TestObjectsInArraysAreSearchedAndEscaped(t *testing.T) {
	fields, err := container.ParseFields([]byte(`{"items":[{"name":"<b>needle</b>"}]}`))
	require.NoError(t, err)
	event := &container.LogEvent{Type: container.LogTypeComplex, Message: fields}

	re, err := ParseRegex("needle")
	require.NoError(t, err)
	require.True(t, Search(re, event))

	EscapeHTMLValues(event)

	out, err := event.Message.(container.Fields[any]).MarshalJSON()
	require.NoError(t, err)
	assert.Equal(t, `{"items":[{"name":"&lt;b&gt;<mark>needle</mark>&lt;/b&gt;"}]}`, string(out))
}

// Seven digits is where %v turns a float64 into "1.234567e+06".
func TestLargeNumbersAreSearchedAsShown(t *testing.T) {
	tests := []struct{ query, line, want string }{
		{"1234567", `{"id":1234567}`, `{"id":"<mark>1234567</mark>"}`},
		{"1766456789", `{"req":{"ts":1766456789012}}`, `{"req":{"ts":"<mark>1766456789</mark>012"}}`},
		{"1048576", `{"sizes":[1048576]}`, `{"sizes":["<mark>1048576</mark>"]}`},
		{"0.00001", `{"cost":0.00001}`, `{"cost":"<mark>0.00001</mark>"}`},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			fields, err := container.ParseFields([]byte(tt.line))
			require.NoError(t, err)
			event := &container.LogEvent{Type: container.LogTypeComplex, Message: fields}
			re, err := ParseRegex(tt.query)
			require.NoError(t, err)
			require.True(t, Search(re, event))
			EscapeHTMLValues(event)

			out, err := event.Message.(container.Fields[any]).MarshalJSON()
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(out))
		})
	}
}

func TestSearchMatchesLargeIntegerAsLogged(t *testing.T) {
	fields, err := container.ParseFields([]byte(`{"id":1872934567890123457,"ids":[1872934567890123458]}`))
	require.NoError(t, err)
	event := &container.LogEvent{Type: container.LogTypeComplex, Message: fields}
	re, err := ParseRegex("789012345[78]")
	require.NoError(t, err)
	require.True(t, NewPatternMatcher(re, "<", ">").MarkInLogEvent(event))
	id, _ := fields.Get("id")
	assert.Equal(t, "187293456<7890123457>", id)
	ids, _ := fields.Get("ids")
	assert.Equal(t, []any{"187293456<7890123458>"}, ids)
}

func TestSearchMatchesDecimalAsLogged(t *testing.T) {
	fields, err := container.ParseFields([]byte(`{"price":10.50}`))
	require.NoError(t, err)
	re, err := ParseRegex(`10\.50`)
	require.NoError(t, err)
	require.True(t, NewPatternMatcher(re, "<", ">").MarkInLogEvent(&container.LogEvent{Type: container.LogTypeComplex, Message: fields}))
	price, _ := fields.Get("price")
	assert.Equal(t, "<10.50>", price)
}
