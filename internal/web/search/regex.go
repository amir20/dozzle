package search

import (
	"encoding/json/jsontext"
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

// CreateRegex compiles a regex pattern with optional case-insensitive flag
func CreateRegex(pattern string, caseInsensitive bool) (*regexp.Regexp, error) {
	flags := ""
	if caseInsensitive || pattern == strings.ToLower(pattern) {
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
			formatted := formatScalar(value)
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
			formatted := formatScalar(value)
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
			formatted := formatScalar(value)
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

// formatScalar writes a number or bool the way the viewer shows it. %v switches to
// an exponent at seven digits, so 1234567 would only be found as "1.234567e+06".
func formatScalar(value any) string {
	if f, ok := value.(float64); ok {
		return jsontext.Float(f).String()
	}
	return fmt.Sprintf("%v", value)
}

func (pm *PatternMatcher) markString(value string) (string, bool) {
	if pm.Regex.MatchString(value) {
		replaced := pm.Regex.ReplaceAllString(value, pm.MarkerStart+"$0"+pm.MarkerEnd)
		return replaced, true
	}

	return value, false
}
