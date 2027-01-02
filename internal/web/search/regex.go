package search

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/amir20/dozzle/internal/container"
	"github.com/rs/zerolog/log"
)

// PatternMatcher defines the interface for a regex pattern matcher
type PatternMatcher struct {
	Regex       *regexp.Regexp
	MarkerStart string
	MarkerEnd   string
}

// NewPatternMatcher creates a new pattern matcher with the specified regex and markers
func NewPatternMatcher(re *regexp.Regexp, markerStart, markerEnd string) *PatternMatcher {
	return &PatternMatcher{
		Regex:       re,
		MarkerStart: markerStart,
		MarkerEnd:   markerEnd,
	}
}

// escapeSequence matches a backslash and the character after it, which is syntax
// and not text. The class name in `\p{Lu}` stays, since it can ask for upper case.
var escapeSequence = regexp.MustCompile(`\\.`)

// hasUpperCase reports whether the text a pattern looks for has an upper-case
// letter. The S in `timeout\S+` is not one.
func hasUpperCase(pattern string) bool {
	text := escapeSequence.ReplaceAllString(pattern, "")
	return text != strings.ToLower(text)
}

// ParseRegex compiles a search. It ignores case unless the search has an upper-case letter.
func ParseRegex(pattern string) (*regexp.Regexp, error) {
	flags := ""
	if !hasUpperCase(pattern) {
		flags = "(?i)"
	}

	re, err := regexp.Compile(flags + pattern)
	if err != nil {
		log.Debug().Err(err).Str("pattern", pattern).Msg("failed to compile regex")
		return nil, err
	}

	return re, nil
}

// MarkInLogEvent applies the pattern matcher to the log event's message
func (pm *PatternMatcher) MarkInLogEvent(logEvent *container.LogEvent) bool {
	switch value := logEvent.Message.(type) {
	case string:
		if marked, first, found := pm.mark(value); found {
			// Markers inside a hidden timestamp would shift its length and cut
			// through the <mark>. The user searched for it, so show it instead.
			if first < logEvent.TimestampPrefix {
				logEvent.TimestampPrefix = 0
			}
			logEvent.Message = marked
			return true
		}

	case []container.LogFragment:
		found := false
		for i, fragment := range value {
			if marked, first, ok := pm.mark(fragment.Message); ok {
				if first < fragment.TimestampPrefix {
					value[i].TimestampPrefix = 0
				}
				value[i].Message = marked
				found = true
			}
		}
		return found

	case container.Fields[any]:
		return pm.markMapAny(value)

	case container.Fields[string]:
		return pm.markMapString(value)

	case map[string]any:
		return pm.markMap(value)

	case map[string]string:
		found := false
		for key, val := range value {
			if replaced, matched := pm.markString(val); matched {
				value[key] = replaced
				found = true
			}
		}
		return found

	default:
		log.Debug().Type("type", value).Msg("unknown logEvent type")
	}

	return false
}

func (pm *PatternMatcher) markMapAny(fields container.Fields[any]) bool {
	found := false
	for i, pair := range fields {
		switch value := pair.Value.(type) {
		case string:
			if replaced, matched := pm.markString(value); matched {
				found = true
				fields[i].Value = replaced
			}

		case []any:
			if pm.markArray(value) {
				found = true
			}

		case container.Fields[any]:
			if pm.markMapAny(value) {
				found = true
			}

		case container.Fields[string]:
			if pm.markMapString(value) {
				found = true
			}

		case map[string]any:
			if pm.markMap(value) {
				found = true
			}

		case int, float64, json.Number, bool:
			formatted := fmt.Sprintf("%v", container.ReadableNumbers(value))
			if pm.Regex.MatchString(formatted) {
				fields[i].Value = pm.Regex.ReplaceAllString(formatted, pm.MarkerStart+"$0"+pm.MarkerEnd)
				found = true
			}

		default:
			log.Debug().Type("type", value).Msg("unknown logEvent type inside markMapAny")
		}
	}

	return found
}

func (pm *PatternMatcher) markMap(data map[string]any) bool {
	found := false
	for key, value := range data {
		switch value := value.(type) {
		case string:
			if replaced, matched := pm.markString(value); matched {
				found = true
				data[key] = replaced
			}
		case []any:
			if pm.markArray(value) {
				found = true
			}

		case map[string]any:
			if pm.markMap(value) {
				found = true
			}

		case int, float64, json.Number, bool:
			formatted := fmt.Sprintf("%v", container.ReadableNumbers(value))
			if pm.Regex.MatchString(formatted) {
				data[key] = pm.Regex.ReplaceAllString(formatted, pm.MarkerStart+"$0"+pm.MarkerEnd)
				found = true
			}
		default:
			log.Debug().Type("type", value).Msg("unknown logEvent type inside markMap")
		}
	}

	return found
}

func (pm *PatternMatcher) markMapString(fields container.Fields[string]) bool {
	found := false
	for i, pair := range fields {
		if replaced, matched := pm.markString(pair.Value); matched {
			found = true
			fields[i].Value = replaced
		}
	}
	return found
}

func (pm *PatternMatcher) markArray(data []any) bool {
	found := false
	for i, value := range data {
		switch value := value.(type) {
		case string:
			if replaced, matched := pm.markString(value); matched {
				found = true
				data[i] = replaced
			}
		case int, float64, json.Number, bool:
			formatted := fmt.Sprintf("%v", container.ReadableNumbers(value))
			if pm.Regex.MatchString(formatted) {
				data[i] = pm.Regex.ReplaceAllString(formatted, pm.MarkerStart+"$0"+pm.MarkerEnd)
				found = true
			}
		case []any:
			if pm.markArray(value) {
				found = true
			}
		case container.Fields[any]:
			if pm.markMapAny(value) {
				found = true
			}
		case container.Fields[string]:
			if pm.markMapString(value) {
				found = true
			}
		case map[string]any:
			if pm.markMap(value) {
				found = true
			}
		}
	}

	return found
}

func (pm *PatternMatcher) markString(value string) (string, bool) {
	marked, _, found := pm.mark(value)
	return marked, found
}

// mark puts markers around every match in value and returns where the first one
// starts. It searches the text without color codes, as the reader sees it. A match
// that spans a code is marked on both sides of it, so no marker ends up inside a
// code and no <mark> crosses the <span> that the code becomes.
func (pm *PatternMatcher) mark(value string) (marked string, first int, found bool) {
	matches := pm.Regex.FindAllStringIndex(container.StripANSI(value), -1)
	if matches == nil {
		return value, 0, false
	}

	first = len(value)
	var out strings.Builder
	pos, seen := 0, 0 // how much of value is written, and of the text without codes
	for _, code := range append(container.IndexANSI(value), []int{len(value), len(value)}) {
		end := seen + code[0] - pos
		for len(matches) > 0 && matches[0][0] < end {
			from, to := max(matches[0][0], seen), min(matches[0][1], end)
			if from < to {
				start := pos + from - seen
				first = min(first, start)
				out.WriteString(value[pos:start] + pm.MarkerStart + value[start:start+to-from] + pm.MarkerEnd)
				pos, seen = start+to-from, to
			}
			if matches[0][1] > end {
				break
			}
			matches = matches[1:]
		}
		out.WriteString(value[pos:code[1]])
		pos, seen = code[1], end
	}
	return out.String(), first, true
}
