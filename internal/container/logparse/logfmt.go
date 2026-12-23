package logparse

import (
	"errors"
	"strconv"
	"strings"

	"github.com/amir20/dozzle/internal/container"
)

// ParseLogFmt parses a log entry in logfmt format and returns a map of key-value pairs.
func ParseLogFmt(log string) (container.Fields[string], error) {
	var result container.Fields[string]
	var key, value string
	inQuotes, escaping, isKey := false, false, true
	start := 0

	for i := 0; i < len(log); i++ {
		char := log[i]
		if isKey {
			if char == '=' {
				if start >= i {
					return nil, errors.New("invalid format: key is empty")
				}
				key = log[start:i]
				if strings.Contains(key, "://") {
					// "http://host:8888/lab?token=abc" is a URL, not a key and its value.
					return nil, errors.New("invalid format: URL in key")
				}
				isKey = false
				start = i + 1
			} else if char == ' ' || char == '\t' {
				if i > start {
					return nil, errors.New("invalid format: unexpected space in key")
				}
				// Skip extra separators before a key so they do not
				// end up as part of the key name.
				start = i + 1
			}

		} else {
			if inQuotes {
				if escaping {
					escaping = false
				} else if char == '\\' {
					escaping = true
				} else if char == '"' {
					value = unescapeQuoted(log[start-1 : i+1])
					result = append(result, container.Field[string]{Key: key, Value: value})
					inQuotes = false
					isKey = true
					// Leading separators are skipped in key mode, so don't assume one here.
					start = i + 1
				}
			} else {
				if char == '"' {
					if i > start {
						// A quote may only open a value, never sit inside a bare one.
						return nil, errors.New("invalid format: unexpected quote in value")
					}
					inQuotes = true
					start = i + 1
				} else if char == ' ' || char == '\t' {
					value = log[start:i]
					result = append(result, container.Field[string]{Key: key, Value: value})
					isKey = true
					start = i + 1
				}
			}
		}
	}

	// The line ended inside a key or a value that no separator closed.
	if isKey {
		if start < len(log) {
			return nil, errors.New("invalid format: unexpected key without value")
		}
	} else {
		if inQuotes {
			return nil, errors.New("invalid format: unclosed quotes")
		}
		result = append(result, container.Field[string]{Key: key, Value: log[start:]})
	}

	if len(result) == 0 {
		return nil, errors.New("invalid format: no key-value pairs")
	}

	return result.Compact(), nil
}

// unescapeQuoted decodes a quoted logfmt value (including the surrounding
// quotes) so escape sequences like \" and \\ produced by logfmt encoders
// (logrus, go-kit, go-logfmt) yield the original text instead of leaking
// backslashes into the parsed value. If the sequence is not decodable, the
// raw content between the quotes is returned unchanged.
func unescapeQuoted(quoted string) string {
	raw := quoted[1 : len(quoted)-1]
	if !strings.ContainsRune(raw, '\\') {
		return raw
	}
	if unquoted, err := strconv.Unquote(quoted); err == nil {
		return unquoted
	}
	return raw
}
