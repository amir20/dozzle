package logparse

import (
	"strings"

	"github.com/amir20/dozzle/internal/container"
)

// IsErrorLine reports whether line, as Docker returns it with its timestamp
// prefix, is one the stream would show at the error or fatal level.
//
// It exists for counting, where running the full level guesser on every line
// costs more than reading the log. Most lines carry none of the words an error
// level is spelled with, so a single byte scan rules them out and only the few
// that remain pay for the real guess. That keeps the answer identical to the
// level the line gets on its own. The viewer can show another one when it groups
// the line: a traceback after a warning is part of the warning there, and an
// error here.
func IsErrorLine(line string, std container.StdType) bool {
	if !mayBeError(line) {
		return false
	}
	switch guessLogLevel(createEvent(line, std)) {
	case "error", "fatal":
		return true
	}
	return false
}

// mayBeError is a superset test for the error and fatal aliases in logLevels
// (error, err, eror, fail, fatal, sev, severe, crit, critical, emerg), the
// upper-case-only PANIC, the tagged-only alert, emergency, ftl and pnc, their
// single-letter forms, the crash headers of isCrashHeader, the numeric levels of pino, Monolog and
// OpenTelemetry, and the severity codes of MongoDB. A false negative would hide
// an error from the count, so anything ambiguous passes.
func mayBeError(line string) bool {
	message := line
	if _, after, ok := strings.Cut(line, " "); ok {
		message = after
	}
	message = container.StripANSI(message)

	sawBrace := false
	for i := 0; i+2 < len(message); i++ {
		// ORing in 0x20 lowercases ASCII letters and leaves every byte that could
		// alias one of the letters below unchanged.
		switch message[i] | 0x20 {
		case 'a':
			if i+4 < len(message) && message[i+1]|0x20 == 'l' && message[i+2]|0x20 == 'e' &&
				message[i+3]|0x20 == 'r' && message[i+4]|0x20 == 't' {
				return true
			}
		case 't': // "Traceback (most recent call last):"
			if strings.HasPrefix(message[i:], "Traceback") {
				return true
			}
		case 'e':
			if isKlog(message[i:]) || strings.HasPrefix(message[i:], "Exception in thread") {
				return true
			}
			if message[i+1]|0x20 == 'r' && message[i+2]|0x20 == 'r' {
				return true
			}
			if message[i+1] == '!' { // Telegraf's "E! "
				return true
			}
			// log15's "eror".
			if i+3 < len(message) && message[i+1]|0x20 == 'r' && message[i+2]|0x20 == 'o' && message[i+3]|0x20 == 'r' {
				return true
			}
			// emerg, and emergency with it.
			if i+4 < len(message) && message[i+1]|0x20 == 'm' && message[i+2]|0x20 == 'e' &&
				message[i+3]|0x20 == 'r' && message[i+4]|0x20 == 'g' {
				return true
			}
		case 'f':
			if isKlog(message[i:]) {
				return true
			}
			if message[i+1]|0x20 == 't' && message[i+2]|0x20 == 'l' {
				return true
			}
			if i+3 < len(message) && message[i+1]|0x20 == 'a' {
				c2, c3 := message[i+2]|0x20, message[i+3]|0x20
				if (c2 == 'i' && c3 == 'l') || (c2 == 't' && c3 == 'a') {
					return true
				}
			}
		case 's':
			if message[i+1]|0x20 == 'e' && message[i+2]|0x20 == 'v' {
				return true
			}
		case 'c':
			if i+3 < len(message) && message[i+1]|0x20 == 'r' && message[i+2]|0x20 == 'i' && message[i+3]|0x20 == 't' {
				return true
			}
		case 'p':
			if message[i+1]|0x20 == 'n' && message[i+2]|0x20 == 'c' {
				return true
			}
			// PANIC and logrus's PANI are fatal in upper case; lower-case panic
			// in prose also passes here and is rejected by the full guess.
			if i+3 < len(message) && message[i+1]|0x20 == 'a' && message[i+2]|0x20 == 'n' &&
				message[i+3]|0x20 == 'i' {
				return true
			}
		case '[' | 0x20:
			// '[' | 0x20 is '{', so this arm also sees '{'. Both are cheap to check.
			if message[i] == '[' && (message[i+1] == 'E' || message[i+1] == 'F') && message[i+2] == ']' {
				return true
			}
			// Tornado's "[E 261224 18:28:39 web:1871]", where C is critical.
			if message[i] == '[' && strings.IndexByte("EC", message[i+1]) >= 0 && message[i+2] == ' ' {
				return true
			}
			if message[i] == '{' {
				sawBrace = true
			}
		}
	}

	// Numeric levels, GELF's included, and MongoDB's codes only mean anything inside JSON. The object does not have
	// to open the line: parsePrefixedJSON also reads one after a text prefix,
	// and a plain object may carry leading whitespace.
	if sawBrace {
		// Re-encoding a MongoDB log can add spaces around the colon.
		// Check the key and code separately and let mongoLevel verify the fields.
		return hasNumericErrorLevel(message) || strings.Contains(message, `"severityNumber"`) ||
			strings.Contains(message, `"short_message"`) ||
			strings.Contains(message, `"s"`) && (strings.Contains(message, `"E"`) || strings.Contains(message, `"F"`))
	}
	return false
}

// isKlog reports whether s starts like klog's "E0806 14:55:55.980915 ...", the
// letter glued to the date. An app's own timestamp can come before it.
func isKlog(s string) bool {
	return (s[0] == 'E' || s[0] == 'F') && isDigit(s[1]) && klogPrefix.MatchString(s)
}

// hasNumericErrorLevel reports whether message holds a "level" key whose
// numeric value starts with 4, 5 or 6 (pino 40/50/60, Monolog 400-600),
// allowing JSON whitespace around the colon: `"level" : 50` is as much an
// error as `"level":50`.
func hasNumericErrorLevel(message string) bool {
	for rest := message; ; {
		i := strings.Index(rest, `"level"`)
		if i < 0 {
			return false
		}
		rest = rest[i+len(`"level"`):]
		j := 0
		for j < len(rest) && (rest[j] == ' ' || rest[j] == '\t') {
			j++
		}
		if j >= len(rest) || rest[j] != ':' {
			continue
		}
		j++
		for j < len(rest) && (rest[j] == ' ' || rest[j] == '\t') {
			j++
		}
		if j < len(rest) && rest[j] >= '4' && rest[j] <= '6' {
			return true
		}
	}
}
