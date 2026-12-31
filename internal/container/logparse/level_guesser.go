package logparse

import (
	"cmp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amir20/dozzle/internal/container"
)

var SupportedLogLevels map[string]struct{}

// Canonical names (the first of each group) must match Level in assets/models/LogEntry.ts.
// A new error or fatal alias must also pass mayBeError; TestMayBeErrorKnowsEveryAlias checks it.
var logLevels = [][]string{
	{"error", "err", "eror", "fail"},
	{"warn", "warning", "wrn"},
	{"info", "inf", "information", "notice", "note"},
	{"debug", "dbg", "dbug"},
	{"trace", "trce", "verbose", "vrb", "ver", "vbs", "tracedebug", "heavydebug"},
	{"fatal", "sev", "severe", "crit", "critical", "emerg", "dpanic"},
}

// aliasToCanonical maps every alias to its canonical level name.
var aliasToCanonical = map[string]string{}

// upperOnlyLevels are level words that only mean a level in upper case. "LOG"
// is the info level of Postgres and NestJS, but "log" in prose is just a word.
// "PANIC" is Postgres's worst level, but a Go "recovered from panic: ... error:"
// is an error, not two levels. The rest are the four-letter codes of supervisord
// and logrus.
var upperOnlyLevels = map[string]string{"LOG": "info", "PANIC": "fatal", "ERRO": "error", "DEBG": "debug", "DEBU": "debug", "TRAC": "trace", "BLAT": "trace", "FATA": "fatal", "PANI": "fatal"}

// taggedOnlyLevels are the syslog severities above critical that are also
// everyday words. They only count as a level field ("severity":"ALERT"), as a
// bracketed tag (nginx "[alert] 1#1: ...") or in a header like Monolog's
// "production.ALERT: ...". The short names of Serilog and zerolog are here too,
// since Pi-hole's engine is called FTL ("INFO: FTL branch: master") and TRC-20
// is a token. "[System]" is what MySQL 8 writes for startup and shutdown.
var taggedOnlyLevels = map[string]string{"alert": "fatal", "emergency": "fatal", "ftl": "fatal", "pnc": "fatal", "system": "info", "trc": "trace"}

// fieldOnlyLevels are the winston (npm) and Loguru levels that are ordinary words in
// text, so they only count as a level field.
var fieldOnlyLevels = map[string]string{"http": "info", "silly": "trace", "success": "info"}

// cutShape cuts a prefix of the given shape off s. In the shape a 0 stands for any
// digit, A for an upper-case and a for a lower-case letter. The rest is literal.
func cutShape(s, shape string) (rest string, ok bool) {
	if len(s) < len(shape) {
		return s, false
	}
	for i := range len(shape) {
		c := s[i]
		switch shape[i] {
		case '0':
			ok = isDigit(c)
		case 'A':
			ok = c >= 'A' && c <= 'Z'
		case 'a':
			ok = c >= 'a' && c <= 'z'
		default:
			ok = c == shape[i]
		}
		if !ok {
			return s, false
		}
	}
	return s[len(shape):], true
}

// hasKlogPrefix matches the Kubernetes klog/glog header, where the single-letter
// level is glued straight onto the timestamp with no separator, e.g.
//
//	E0806 14:55:55.980915       1 fsHandler.go:121] failed to collect ...
//	E20250211 04:32:53.433494   449 raft_server.cpp:181] Unable to resolve host ...
//	E0000 00:00:1798671303.151907   16887 ssl_transport_security.cc:755] Could not load ...
//
// Used by the whole Kubernetes toolchain (kubelet, kube-*, cAdvisor, etcd
// tooling). glog in C++ also writes the year, as Typesense does. Abseil, in gRPC
// and TensorFlow, writes a zero date and Unix seconds until the program sets up
// its logging, which Python programs rarely do. The full
// "L[yyyy]mmdd hh:mm:ss.uuuuuu" shape is required so ordinary prose starting
// with a capital letter cannot match.
func hasKlogPrefix(s string) bool {
	if s == "" || strings.IndexByte("EWIDFTV", s[0]) < 0 {
		return false
	}
	rest, ok := cutShape(s[1:], "0000")
	if !ok {
		return false
	}
	rest, _ = cutShape(rest, "0000")
	if _, ok = cutShape(rest, " 00:00:00.000000"); !ok {
		_, ok = cutShape(rest, " 00:00:0000000000.000000")
	}
	return ok
}

// isTornado matches the header of Tornado's log format, which Jupyter uses
// too. The date is left out by older Jupyter versions, e.g.
//
//	[E 261224 18:28:39 web:1871] Uncaught exception GET /
//	[W 2026-12-24 18:28:39.123 ServerApp] 404 GET /api/x
//	[I 18:28:39.123 NotebookApp] Serving notebooks
func isTornado(s string) bool {
	if len(s) < 3 || s[0] != '[' || strings.IndexByte("EWIDC", s[1]) < 0 || s[2] != ' ' {
		return false
	}
	rest, ok := cutShape(s[3:], "000000 ")
	if !ok {
		rest, _ = cutShape(rest, "0000-00-00 ")
	}
	_, ok = cutShape(rest, "00:00:00")
	return ok
}

var redisTimes = []string{
	"00 Aaa 0000 00:00:00.000 ",
	"0000-00-00T00:00:00.000+00:00 ",
	"0000-00-00T00:00:00.000-00:00 ",
	"0000000000000 ",
}

var redisLevels = map[byte]string{'.': "debug", '-': "info", '*': "info", '#': "warn"}

// isZerologTime matches the default time of zerolog's console writer, the only one
// after which a taggedOnlyLevels word is a level: "7:00AM FTL cannot start".
func isZerologTime(s string) bool {
	rest, ok := cutShape(s, "00:00")
	if !ok {
		rest, ok = cutShape(s, "0:00")
	}
	return ok && (rest == "AM " || rest == "PM ")
}

// cutTimestamp cuts a timestamp and the space after it off the start of the line.
// The offset is there when the program uses a time zone other than UTC, e.g. VictoriaMetrics:
//
//	2024-05-27T10:17:22.125+0200	info	VictoriaMetrics/lib/logger/flag.go:12	build version: ...
func cutTimestamp(s string) string {
	rest, ok := cutShape(s, "0000-00-00")
	if !ok {
		if rest, ok = cutShape(s, "0000/00/00"); !ok {
			return s
		}
	}
	if rest != "" && (rest[0] == 'T' || rest[0] == ' ') {
		if afterClock, ok := cutClock(rest[1:]); ok && startsWithSpace(afterClock) {
			rest = afterClock
		}
	}
	if !startsWithSpace(rest) {
		return s
	}
	return strings.TrimLeft(rest, " \t\n\f\r")
}

// cutClock cuts "10:17:22", with an optional fraction and offset, or "10:17AM".
func cutClock(s string) (rest string, ok bool) {
	rest, ok = cutShape(s, "00:00:00")
	if !ok {
		if rest, ok = cutShape(s, "00:00"); !ok || !strings.HasPrefix(rest, "AM") && !strings.HasPrefix(rest, "PM") {
			return s, false
		}
		return rest[2:], true
	}
	if len(rest) > 1 && (rest[0] == '.' || rest[0] == ',') && isDigit(rest[1]) {
		rest = strings.TrimLeft(rest[1:], "0123456789")
	}
	for _, zone := range []string{"Z", "+00:00", "-00:00", "+0000", "-0000"} {
		if afterZone, ok := cutShape(rest, zone); ok {
			return afterZone, true
		}
	}
	return rest, true
}

func startsWithSpace(s string) bool {
	return s != "" && strings.IndexByte(" \t\n\f\r", s[0]) >= 0
}

func init() {
	SupportedLogLevels = map[string]struct{}{"unknown": {}}
	for _, group := range logLevels {
		SupportedLogLevels[group[0]] = struct{}{}
		for _, alias := range group {
			aliasToCanonical[alias] = group[0]
		}
	}
}

var singleLetterToLevel = map[byte]string{
	'E': "error",
	'W': "warn",
	'I': "info",
	'D': "debug",
	'T': "trace",
	'F': "fatal",
	'V': "trace",
}

// maxHeaderWords is how many ordinary words, such as a host or thread name, may
// come before the level. After them the line is prose.
const maxHeaderWords = 2

// maxBracketBytes is how far to look for a closing bracket. Without a limit, a
// long line of opening ones takes quadratic time.
const maxBracketBytes = 256

// guessFromString reads the level of a plain text line in one pass. Loggers
// write a header (timestamps, brackets, thread and logger names), then the
// level, then the message. So the first level word in the header is the level,
// whatever the message says: "[api] info: upstream returned ERROR 502" is info.
//
// Without a level in the header, one written like a level further in counts
// ("request failed with error: x"), but two different ones written the same way
// are ambiguous.
func guessFromString(value string) string {
	s := container.StripANSI(value)
	if level := telegrafLevel(s); level != "" {
		return level
	}
	s = cutTimestamp(s)
	if hasKlogPrefix(s) {
		return singleLetterToLevel[s[0]]
	}
	if isTornado(s) {
		return cmp.Or(singleLetterToLevel[s[1]], "fatal") // C is critical
	}
	if level := redisLevel(s); level != "" {
		return level
	}
	if isCrashHeader(s) {
		return "error"
	}

	w := levelWord{s: s}
	message, messagePlace, tagged := "", notLevel, ""
	for i := 0; i < len(s); {
		if !isWordByte(s[i]) {
			if b := strings.IndexByte("[({<", s[i]); b >= 0 && (i >= w.close || s[i] == '[') { // "(try 2 [ERROR] ...)"
				if n := strings.IndexByte(s[i:min(len(s), i+maxBracketBytes)], "])}>"[b]); n > 0 {
					w.open, w.close = i, i+n
				}
			}
			i++
			continue
		}
		w.start = i
		for i < len(s) && isWordByte(s[i]) {
			i++
		}
		w.end = i

		level, place := w.read()
		switch {
		case place == inHeader && w.words <= maxHeaderWords && message == "":
			if w.bracketed() {
				if next := w.nextBracketLevel(); next != "" && next != level {
					return "unknown" // "[INFO] [DEBUG] x"
				}
			}
			return level
		case place == inHeader || place == inMessage:
			if message == "" {
				message, messagePlace = level, place
			} else if place == messagePlace && level != message {
				message = "unknown"
			}
		case place == inTag && tagged == "":
			tagged = level
		}
		if w.isProse() {
			w.words++
		}
	}
	return cmp.Or(message, tagged, "unknown")
}

// telegrafLevel returns the level of a Telegraf line, or "" when it is not one. The
// level is a letter and "!" right after an RFC 3339 time:
//
//	2022-02-26T23:03:30Z E! [inputs.ping] Error in plugin: ping6: illegal option -- x
func telegrafLevel(s string) string {
	stamp, rest, _ := strings.Cut(s[:min(len(s), 40)], " ")
	if len(rest) < 3 || rest[1:3] != "! " || strings.IndexByte("EWIDT", rest[0]) < 0 {
		return ""
	}
	if _, err := time.Parse(time.RFC3339, stamp); err != nil {
		return ""
	}
	return singleLetterToLevel[rest[0]]
}

// redisLevel returns the level of a Redis or Valkey line, or "" when it is not
// one. The level is a single character after the pid, role letter and timestamp, e.g.
//
//	1:M 25 Dec 2026 07:30:00.123 * Ready to accept connections tcp
//	1:M 25 Dec 2026 07:30:00.128 # Could not create server TCP listening socket
//
// The role is X (sentinel), C (RDB/AOF child), S (replica) or M (primary).
// Valkey can stamp the same header in ISO 8601 or epoch millis instead of the
// legacy date. The character is "." debug, "-" verbose, "*" notice or "#"
// warning; verbose and notice both map to info, as in the syslog levels Redis
// itself maps them to (LOG_INFO and LOG_NOTICE). There is no error level.
func redisLevel(s string) string {
	rest := strings.TrimLeft(s, "0123456789")
	if len(rest) == len(s) || len(rest) < 3 || rest[0] != ':' || strings.IndexByte("XCSM", rest[1]) < 0 || rest[2] != ' ' {
		return ""
	}
	for _, shape := range redisTimes {
		if level, ok := cutShape(rest[3:], shape); ok && len(level) > 1 && level[1] == ' ' {
			return redisLevels[level[0]]
		}
	}
	return ""
}

const traceback = "Traceback (most recent call last):"

// isCrashHeader reports whether s is the first line a runtime prints when a program
// dies of an error nobody caught. The lines after it have no level and join it.
//
//	Traceback (most recent call last):
//	Exception in thread "main" java.lang.RuntimeException: start failed
//	panic: boom
//	thread 'main' (55204075) panicked at m.rs:1:156:
func isCrashHeader(s string) bool {
	return strings.HasPrefix(s, traceback) ||
		strings.HasPrefix(s, "Exception in thread ") ||
		strings.HasPrefix(s, "panic: ") ||
		strings.HasPrefix(s, "thread '") && strings.Contains(s, " panicked at ")
}

type levelPlace int

const (
	notLevel  levelPlace = iota
	inHeader             // written the way a logger writes its level
	inMessage            // could be a level or part of a sentence
	inTag                // "[alert]": can name a component, so only read when nothing else is
)

// levelWord is a word of the line s and what the scan knows about its place.
type levelWord struct {
	s           string
	start, end  int
	open, close int // the last bracket pair
	words       int // ordinary words before it, outside brackets
}

// around returns the bytes on both sides of the word, a space at the ends of the
// line and for a carriage return, which a progress line is cleared with.
func (w levelWord) around() (before, after byte) {
	before, after = ' ', ' '
	if w.start > 0 {
		before = w.s[w.start-1]
	}
	if w.end < len(w.s) {
		after = w.s[w.end]
	}
	if before == '\r' {
		before = ' '
	}
	if after == '\r' {
		after = ' '
	}
	return before, after
}

// bracketed reports whether the word is all its bracket holds: "[ERROR]", "[ info ]".
func (w levelWord) bracketed() bool {
	return w.start < w.close && w.s[w.open] == '[' && strings.TrimSpace(w.s[w.open+1:w.close]) == w.s[w.start:w.end]
}

// read returns the level the word spells, if any, and how sure its neighbours make it.
func (w levelWord) read() (string, levelPlace) {
	word := w.s[w.start:w.end]
	before, after := w.around()
	if len(word) == 1 {
		// "[E]", but not the generic or index in "GetAsync[T](" and "items[I]".
		level, ok := singleLetterToLevel[word[0]]
		if ok && w.bracketed() && w.close-w.open == 2 && (w.open == 0 || !isWordByte(w.s[w.open-1])) {
			return level, inHeader
		}
		return "", notLevel
	}
	if w.start == 0 && after == ' ' {
		word = strings.TrimRight(word, "0123456789") // "Warning0806 14:55:55"
	}
	// Loguru's level column: "| SUCCESS  | app:run:9 - Backup finished"
	if word == "SUCCESS" && w.words == 0 && w.runeBefore() == '|' && strings.HasPrefix(strings.TrimLeft(w.s[w.end:], " "), "|") {
		return "info", inHeader
	}
	level, upper, taggedOnly := lookupLevel(word)
	if level == "" {
		return "", notLevel
	}
	if w.bracketed() {
		if taggedOnly {
			return level, inTag
		}
		return level, inHeader
	}

	_, upperOnly := upperOnlyLevels[word]
	previous := w.runeBefore()
	inBracket := w.start < w.close
	path := inBracket && !upper && strings.HasSuffix(w.s[:w.start], "::") // "[tower_http::trace::on_failure]"
	if inBracket && strings.TrimSpace(w.s[w.end:w.close]) == "" {
		switch {
		case before == ' ' && unicode.IsDigit(previous), // "[09:58:00 ERR]"
			before == ':' && !taggedOnly && !path && w.nextBracketLevel() == "",           // "[core:error]"
			before == '/' && upper && w.open > 0 && w.s[0] == '[' && isDigit(w.s[1]),      // "[07:00:00] [Server thread/INFO]"
			before == '<' && strings.HasSuffix(strings.TrimRight(w.s[:w.open], " "), "}"): // "[ 1 ] {} <Error>", but not XML
			return level, inHeader
		}
	}
	switch {
	case before == '=':
		if w.isLogfmtLevel() {
			return level, inHeader
		}
		return "", notLevel
	case before == '.' && upper && after == ':' && w.words == 0: // "production.ERROR: ..."
		return level, inHeader
	case taggedOnly:
		if upper && after == ' ' && isZerologTime(w.s[:w.start]) {
			return level, inHeader
		}
		return "", notLevel
	case before == ':' && !path && strings.IndexByte(" \t:|,", after) >= 0, // "Zigbee2MQTT:info ", "::INFO::"
		before == '"' && after == '"' && upper: // LL="ERROR"
		return level, inHeader
	case upperOnly && strings.IndexByte(" \t:[", after) < 0: // "PANIC! at the disk"
		return "", notLevel
	case w.start == 0:
		if after == '.' && !w.endsSentence() { // "error.log"
			return "", notLevel
		}
		return level, inHeader
	case upper && strings.HasSuffix(w.s[:w.start], "|-"): // "|-INFO in ch.qos.logback"
		return level, inHeader
	case strings.IndexByte(" \t|[()", before) < 0:
		return "", notLevel
	case before == '(':
		if upper && after == '/' && w.words == 0 { // "web.1:12: (ERROR/3) x", but not "_log(ERROR, msg)"
			return level, inHeader
		}
		return "", notLevel
	case word == "ERR" && after == '!' && w.words <= 1: // "npm ERR! code ELIFECYCLE", right after the tool name
		return level, inHeader
	case w.s[:w.start] == "npm " && !upper && (after == ' ' || after == '\t'): // "npm error code ELIFECYCLE", since npm 10
		return level, inHeader
	case upper && (w.end < len(w.s) || previous == ':') && strings.IndexByte(" \t:|[", after) >= 0: // not "log level set to ERROR"
		return level, inHeader
	}

	// Mostly lower case from here, where only the punctuation tells a level from a word.
	separated := strings.IndexByte("/|:-", after) >= 0
	switch {
	case before == '[': // "[note: ...]"
		return "", notLevel
	case previous != utf8.RuneError && (previous == '\u2139' || !unicode.IsLetter(previous)) &&
		(separated && previous != ',' || strings.HasPrefix(w.s[w.end:], "  ")): // "] info: ", ", Info    CBS", "\u203a \u2139  info   " (Unicode calls \u2139 a letter)
		return level, inHeader
	case separated && before == ' ' && level != "trace": // "runtime error: x", but not "Stack trace:"
		return level, inMessage
	}
	return "", notLevel
}

// isLogfmtLevel reports whether the word is the value of a logfmt level key, in a line
// ParseLogFmt refused for something else in it, such as a key with a space:
//
//	time="2025-05-06T23:24:23Z" level=info msg="Workflow to be dehydrated" Workflow Size=1119
//	[safeline-tengine] level=ERROR msg="exec cmd failed"
//
// Another pair has to follow and no ordinary word may come before, so the settings
// in "set level=debug to see more" and "Server started level=error port=80" are not.
func (w levelWord) isLogfmtLevel() bool {
	head, isKey := strings.CutSuffix(w.s[:w.start], "level=")
	if !isKey {
		head, isKey = strings.CutSuffix(head, "lvl=")
	}
	rest, isValue := strings.CutPrefix(w.s[w.end:], " ")
	key, _, isPair := strings.Cut(rest, "=")
	return isKey && w.words == 0 && (head == "" || strings.HasSuffix(head, " ")) &&
		isValue && isPair && key != "" && !strings.ContainsAny(key, " \t\"")
}

// runeBefore is the last character before the word that is not a space, or
// utf8.RuneError when there is none.
func (w levelWord) runeBefore() rune {
	r, _ := utf8.DecodeLastRuneInString(strings.TrimRight(w.s[:w.start], " \t\r"))
	return r
}

// nextBracketLevel is the level in the bracket right after the word's own.
func (w levelWord) nextBracketLevel() string {
	tag, isBracket := strings.CutPrefix(strings.TrimLeft(w.s[w.close+1:], " "), "[")
	tag, _, _ = strings.Cut(tag, "]")
	level, _, taggedOnly := lookupLevel(strings.TrimSpace(tag))
	if !isBracket || taggedOnly {
		return ""
	}
	return level
}

// isProse reports whether the word belongs to a sentence, not to a header: it is
// no identifier, tag ("nginx:"), file name or time zone.
func (w levelWord) isProse() bool {
	word := w.s[w.start:w.end]
	before, after := w.around()
	return w.start >= w.close && (before == ' ' || before == '\t') &&
		(strings.IndexByte(" \t,;!?", after) >= 0 || after == '.' && w.endsSentence()) &&
		!strings.ContainsAny(word, "0123456789_") &&
		(len(word) > 4 || word != strings.ToUpper(word))
}

// endsSentence reports whether the byte after the word is the last of its
// sentence: "Error. Try again", not "error.log".
func (w levelWord) endsSentence() bool {
	return w.end+1 >= len(w.s) || w.s[w.end+1] == ' '
}

// lookupLevel returns the canonical level word spells, whether it is upper case
// and whether it is one of taggedOnlyLevels.
func lookupLevel(word string) (level string, upper, taggedOnly bool) {
	var buf [12]byte // no level word is longer; keeps the lookup off the heap
	if len(word) < 3 || len(word) > len(buf) {
		return "", false, false
	}
	upper = true
	for i := range len(word) {
		upper = upper && (word[i] < 'a' || word[i] > 'z')
		buf[i] = word[i] | 0x20
	}
	lower := buf[:len(word)]
	if level, ok := aliasToCanonical[string(lower)]; ok {
		return level, upper, false
	}
	if level, ok := upperOnlyLevels[word]; ok {
		return level, true, false
	}
	level, taggedOnly = taggedOnlyLevels[string(lower)]
	return level, upper, taggedOnly
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || isDigit(c)
}
