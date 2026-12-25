package search

import (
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

// quotedLiteral is a \Q...\E span, where everything is literal text.
var quotedLiteral = regexp.MustCompile(`(?s)\\Q.*?(?:\\E|$)`)

// posixCaseClass is a POSIX class that asks for one case. It has no upper-case
// letter of its own, but (?i) folds it to both cases, the same way it would
// fold `\p{Lu}`.
var posixCaseClass = regexp.MustCompile(`\[\[:\^?(?:upper|lower):\]\]`)

// hasUpperCase reports whether the text a pattern looks for has an upper-case
// letter. The S in `timeout\S+` is not one.
func hasUpperCase(pattern string) bool {
	text := escapeSequence.ReplaceAllString(pattern, "")
	if posixCaseClass.MatchString(escapeSequence.ReplaceAllString(quotedLiteral.ReplaceAllString(pattern, ""), "")) {
		return true
	}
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
		if loc := pm.Regex.FindStringIndex(value); loc != nil {
			// Markers inside a hidden timestamp would shift its length and cut
			// through the <mark>. The user searched for it, so show it instead.
			if loc[0] < logEvent.TimestampPrefix {
				logEvent.TimestampPrefix = 0
			}
			logEvent.Message = pm.Regex.ReplaceAllString(value, pm.MarkerStart+"$0"+pm.MarkerEnd)
			return true
		}

	case []container.LogFragment:
		found := false
		for i, fragment := range value {
			if loc := pm.Regex.FindStringIndex(fragment.Message); loc != nil {
				if loc[0] < fragment.TimestampPrefix {
					value[i].TimestampPrefix = 0
				}
				value[i].Message = pm.Regex.ReplaceAllString(fragment.Message, pm.MarkerStart+"$0"+pm.MarkerEnd)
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

		case int, float64, bool:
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

		case int, float64, bool:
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
		case int, float64, bool:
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
	if pm.Regex.MatchString(value) {
		replaced := pm.Regex.ReplaceAllString(value, pm.MarkerStart+"$0"+pm.MarkerEnd)
		return replaced, true
	}

	return value, false
}
