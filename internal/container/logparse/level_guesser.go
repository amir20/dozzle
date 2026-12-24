package logparse

import (
	"maps"
	"regexp"
	"slices"
	"strings"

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
// is an error, not two levels.
var upperOnlyLevels = map[string]string{"LOG": "info", "PANIC": "fatal"}

// taggedOnlyLevels are the syslog severities above critical that are also
// everyday words. They only count as a level field ("severity":"ALERT"), as a
// bracketed tag (nginx "[alert] 1#1: ...") or in a monologHeader. The short
// names of Serilog and zerolog are here too, since Pi-hole's engine is called
// FTL ("INFO: FTL branch: master") and TRC-20 is a token. They also count in a
// bracketedHeader and a zerologHeader.
var taggedOnlyLevels = map[string]string{"alert": "fatal", "emergency": "fatal", "ftl": "fatal", "pnc": "fatal", "trc": "trace"}

// taggedOnlyBracket matches a taggedOnlyLevels word in brackets. "[alert]" can
// also name a component, so it is read only when nothing else on the line looks
// like a level: "[INFO] [alert] rule evaluated" is info.
var taggedOnlyBracket = regexp.MustCompile(`(?i)\[ ?(` + strings.Join(slices.Sorted(maps.Keys(taggedOnlyLevels)), "|") + `) ?\]`)

// levelMatcher extracts a canonical log level from a line. re must expose a
// single capture group holding the level alias, or a single-letter code when
// single is true (mapped via singleLetterToLevel).
type levelMatcher struct {
	re     *regexp.Regexp
	single bool
}

// levelTiers groups matchers by how confidently their shape identifies the log
// level, highest confidence first:
//
//  1. ^<level>     start-of-line prefix: "ERROR: ...", "INF ...", "E0806 14:55:55.980915 ...",
//     "[09:58:00 ERR] ...", "[2026-10-25 06:44:27] WARNING[1]: ...",
//     "[2026-12-23 07:00:00] production.ERROR: ...", "[07:00:00] [Server thread/INFO]: ..."
//  2. [<level>]    bracketed tag / single-letter: "[ERROR]", "[E]"
//  3. > <level>    signale/consola marker: "› ℹ  info      started"
//  4. <tag>:<level> structured prefix: "Zigbee2MQTT:info ", "::INFO::", "[1]: INFO " (a gap only before upper-case)
//  5. "<LEVEL>"    quoted upper-case value: LL="ERROR"
//
// guessFromString walks the tiers in order and stops at the first that matches,
// so a real level prefix at the front of the line always beats a level word
// buried in the message body. Within a tier, two different levels mean the line
// is ambiguous and we return "unknown" rather than guess. Level severity is
// deliberately never a tie-breaker. If no tier matches, midLineMatchers are
// tried, then taggedOnlyBracket.
var levelTiers [][]levelMatcher

// midLineMatchers find a level word somewhere inside the line:
//
//   - <sp><LEVEL>[:<sp>] bare upper-case token: "123 ERROR foo", "UTC [61] LOG:  ..."
//   - <sp><level>[/|:-] separator in any case: " error:", " info|"
//
// Each is read on its own, and two different levels from one of them are
// still ambiguous. Between them, the one that comes first in the line wins: a
// logger writes its level before its message. So "... WARN [StorageService]
// Error: EROFS" is a warning and "[api] info: upstream returned ERROR 502" is
// info.
var midLineMatchers []levelMatcher

// singleLetterBracket matches single-letter levels in brackets, e.g. [I], [E], [W].
// A bracket glued to an identifier is a generic or an index, not a tag: the C#
// stack frame "at HttpClient.GetAsync[T](HttpRequest request)" is not trace.
var singleLetterBracket = regexp.MustCompile(`(?:^|[^\w])\[([EWIDFTV])\]`)

// klogPrefix matches the Kubernetes klog/glog header, where the single-letter
// level is glued straight onto the timestamp with no separator, e.g.
//
//	E0806 14:55:55.980915       1 fsHandler.go:121] failed to collect ...
//
// Used by the whole Kubernetes toolchain (kubelet, kube-*, cAdvisor, etcd
// tooling). The full "Lmmdd hh:mm:ss.uuuuuu" shape is required so ordinary
// prose starting with a capital letter cannot match.
var klogPrefix = regexp.MustCompile(`^([EWIDFTV])\d{4} \d{2}:\d{2}:\d{2}\.\d{6}`)

// bracketedHeader matches a line that opens with a bracket holding a timestamp
// followed by the level, the Serilog default output template
// "[{Timestamp} {Level:u3}]" used by most .NET apps (Cleanuparr, the *arr
// stack):
//
//	[2026-09-28 09:58:00.046 ERR] [MalwareBlocker] Error creating ...
//	[09:58:00 INF] Starting up
//
// The timestamp is inside the bracket, so timestampRegex cannot strip it and
// the [<level>] tier never sees a bare tag. Requiring a digit right before the
// level keeps prose like "[Connection error]" from matching.
func bracketedHeader(joined string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)^\[[^\]]*\d\s+(` + joined + `|ftl|pnc|trc)\s*\]`)
}

// zerologHeader matches the levels of zerolog's console writer that are too
// ambiguous for logLevels, after its default time format:
//
//	7:00AM FTL cannot start
var zerologHeader = regexp.MustCompile(`^\d{1,2}:\d{2}(?:AM|PM) (FTL|PNC|TRC)(?:\s|$)`)

// asteriskHeader matches the Asterisk PBX log line, where a bracketed timestamp
// is followed by the level glued to the thread id, and to the call id when the
// message belongs to a call:
//
//	[2026-10-25 06:44:27] WARNING[1]: res_odbc.c:577 load_odbc_config: ...
//	[2026-10-25 07:12:03] WARNING[2271][C-0000000a]: chan_pjsip.c:2567 request: ...
//
// The timestamp is bracketed, so timestampRegex cannot strip it, and the "[1]"
// after the level hides it from every separator the other matchers look for.
func asteriskHeader(joined string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)^\[[^\]]*\d\]\s+(` + joined + `)\[\d+\](?:\[[^\]]+\])?:`)
}

// monologHeader matches the line format of PHP's Monolog, which Laravel and
// Symfony log with. The level is glued to the channel name:
//
//	[2026-12-23 07:00:00] production.ERROR: Undefined variable $order
//	[2026-12-23T07:00:00.123456+00:00] app.INFO: Matched route "home". [] []
//
// The timestamp is optional because parsePrefixedJSON strips one that repeats
// Docker's before it guesses.
var monologHeader = regexp.MustCompile(`^(?:\[\d[^\]]*\]\s+)?[\w-]+\.(DEBUG|INFO|NOTICE|WARNING|ERROR|CRITICAL|ALERT|EMERGENCY):\s`)

// minecraftHeader matches the log line of Minecraft servers (Vanilla, Forge,
// Fabric), where the level shares a bracket with the thread name:
//
//	[07:00:00] [Server thread/INFO]: Done (3.2s)! For help, type "help"
//	[23Dec2026 07:00:00.123] [main/WARN] [mixin/]: Reference map could not be read
func minecraftHeader(upper string) *regexp.Regexp {
	return regexp.MustCompile(`^\[[^\]]*\d\] \[[^\]]+/(` + upper + `)\]`)
}

// clickhouseHeader matches the ClickHouse server log line, where the level
// sits in angle brackets after a dotted date, the thread id and the query id:
//
//	2026.12.24 07:00:00.123456 [ 1 ] {} <Information> Application: starting up
//	2026.12.24 07:00:01.123456 [ 42 ] {a1b2c3} <Error> TCPHandler: Code: 60. ...
//
// The whole header shape is required so an <error> element in prose or markup
// is not read as a level. ClickHouse spells its levels Trace, Debug,
// Information, Warning, Error and Fatal, all of which aliasToCanonical knows.
func clickhouseHeader(joined string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)^\d{4}\.\d{2}\.\d{2} \d{2}:\d{2}:\d{2}\.\d+ \[ \d+ \] \{[^}]*\} <(` + joined + `)>`)
}

// supervisordLevels are the level codes supervisord writes that no alias
// covers. Its activity log spells every level as four upper-case letters
// after a comma-millis timestamp:
//
//	2026-12-25 00:30:00,124 ERRO unable to clear log directory
//	2026-12-25 00:30:00,128 DEBG 'listener_00' stderr output:
//
// CRIT, WARN and INFO are already in logLevels. These four are read only at
// the start of a line (the timestamp is stripped before the tiers run), so
// "erro" in Portuguese prose and a BLAT assay mid-line stay unknown. BLAT is
// supervisord's "blather", below trace, so it reads as trace.
var supervisordLevels = map[string]string{"ERRO": "error", "DEBG": "debug", "TRAC": "trace", "BLAT": "trace"}

var supervisordHeader = regexp.MustCompile(`^(ERRO|DEBG|TRAC|BLAT)(?:\s|$)`)

var timestampRegex = regexp.MustCompile(`^(?:\d{4}[-/]\d{2}[-/]\d{2}(?:[T ](?:\d{2}:\d{2}:\d{2}(?:[.,]\d+)?Z?|\d{2}:\d{2}(?:AM|PM)))?\s+)`)

func init() {
	SupportedLogLevels = make(map[string]struct{}, len(logLevels)+1)
	var aliases []string
	for _, group := range logLevels {
		canonical := group[0]
		SupportedLogLevels[canonical] = struct{}{}
		for _, alias := range group {
			aliasToCanonical[alias] = canonical
			aliases = append(aliases, alias)
		}
	}
	SupportedLogLevels["unknown"] = struct{}{}

	// Reverse alphabetical puts "warning" before "warn", and keeps aliases with a
	// common prefix together, which regexp factors out. That cuts matching time by a third.
	slices.Sort(aliases)
	slices.Reverse(aliases)
	joined := strings.Join(aliases, "|")
	upperOnly := strings.Join(slices.Sorted(maps.Keys(upperOnlyLevels)), "|")
	upper := strings.ToUpper(joined) + "|" + upperOnly

	levelTiers = [][]levelMatcher{
		{
			{re: regexp.MustCompile(`(?i)^(` + joined + `)(?:[^a-z0-9]|\d+\s|$)`)},
			{re: regexp.MustCompile(`^(` + upperOnly + `)(?::?\s|$)`)},
			{re: klogPrefix, single: true},
			{re: bracketedHeader(joined)},
			{re: asteriskHeader(joined)},
			{re: monologHeader},
			{re: minecraftHeader(upper)},
			{re: clickhouseHeader(joined)},
			{re: zerologHeader},
			{re: supervisordHeader},
		},
		{
			{re: regexp.MustCompile(`(?i)\[ ?(` + joined + `) ?\]`)},
			{re: singleLetterBracket, single: true},
		},
		// Signale/consola: the level is the first word after the "›" marker. [^a-z]
		// cannot cross a letter, so only that first word is considered.
		{{re: regexp.MustCompile(`(?i)\x{203a}[^a-z]*(` + joined + `)(?:[^a-z0-9]|$)`)}},
		// A gap after the colon is only allowed for an upper-case level, so
		// "[1]: INFO" matches but prose like "msg: error handling" does not.
		{
			{re: regexp.MustCompile(`(?i):(` + joined + `)(?:[^a-z0-9]|$)`)},
			{re: regexp.MustCompile(`:\s+(` + upper + `)(?:\s|$)`)},
		},
		{{re: regexp.MustCompile(`"(` + upper + `)"`)}},
	}
	midLineMatchers = []levelMatcher{
		{re: regexp.MustCompile(`\s(` + upper + `)(?::?\s)`)},
		{re: regexp.MustCompile(`(?i) (` + joined + `)[/|:-]`)},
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

func guessFromString(value string) string {
	value = container.StripANSI(value)
	value = timestampRegex.ReplaceAllString(value, "")
	for _, tier := range levelTiers {
		level := ""
		for _, m := range tier {
			for _, match := range m.re.FindAllStringSubmatch(value, -1) {
				canonical := m.canonical(match[1])
				if canonical == "" {
					continue
				}
				if level == "" {
					level = canonical
				} else if level != canonical {
					// Two different levels at the same confidence: ambiguous.
					return "unknown"
				}
			}
		}
		if level != "" {
			return level
		}
	}

	level, first := "unknown", -1
	for _, m := range midLineMatchers {
		found, at := "", -1
		for _, match := range m.re.FindAllStringSubmatchIndex(value, -1) {
			canonical := m.canonical(value[match[2]:match[3]])
			if canonical == "" {
				continue
			}
			if found == "" {
				found, at = canonical, match[2]
			} else if found != canonical {
				found = "unknown"
			}
		}
		if at >= 0 && (first < 0 || at < first) {
			level, first = found, at
		}
	}
	if first < 0 {
		if match := taggedOnlyBracket.FindStringSubmatch(value); match != nil {
			return taggedOnlyLevels[strings.ToLower(match[1])]
		}
	}
	return level
}

// canonical maps a captured level word to its canonical level, or "" when the
// word is not a level.
func (m levelMatcher) canonical(word string) string {
	if m.single {
		return singleLetterToLevel[word[0]]
	}
	if level, ok := upperOnlyLevels[word]; ok {
		return level
	}
	if level, ok := taggedOnlyLevels[strings.ToLower(word)]; ok {
		return level
	}
	if level, ok := supervisordLevels[word]; ok {
		return level
	}
	return aliasToCanonical[strings.ToLower(word)]
}
