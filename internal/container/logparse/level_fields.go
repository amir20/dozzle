package logparse

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/amir20/dozzle/internal/container"

	"github.com/rs/zerolog/log"
)

func guessLogLevel(logEvent *container.LogEvent) string {
	switch value := logEvent.Message.(type) {
	case string:
		return guessFromString(value)

	case container.Fields[any]:
		if value == nil {
			return "unknown"
		}
		// Before the keys: "Level" in a Serilog line is a property of the message.
		if isInfoCLEF(value) {
			return "info"
		}
		for _, key := range levelKeys {
			v, ok := value.Get(key)
			if !ok {
				continue
			}
			switch key {
			case "severityText":
				// severityText is free-form, so a value we cannot map falls
				// through to severityNumber instead of ending the search.
				if s, ok := v.(string); ok {
					if level := otelSeverityText(s); level != "unknown" {
						return level
					}
				}
			case "severityNumber":
				if level := otelSeverityNumber(v); level != "" {
					return level
				}
			default:
				if s, ok := v.(string); ok {
					return normalizeLogLevel(trimSlogOffset(s))
				}
				if n, ok := jsonFloat(v); ok && key == "level" {
					if _, isGELF := value.Get("short_message"); isGELF && syslogLevel(n) != "" {
						return syslogLevel(n)
					}
					if level, ok := numericLevels[n]; ok {
						return level
					}
				}
			}
		}
		if level := ecsLevel(value); level != "" {
			return level
		}
		if level := loguruLevel(value); level != "" {
			return level
		}
		return mongoLevel(value)

	case container.Fields[string]:
		if value == nil {
			return "unknown"
		}
		for _, key := range levelKeys {
			v, ok := value.Get(key)
			if !ok {
				continue
			}
			switch key {
			case "severityText":
				if level := otelSeverityText(v); level != "unknown" {
					return level
				}
			case "severityNumber":
				if level := otelSeverityNumber(v); level != "" {
					return level
				}
			default:
				return normalizeLogLevel(trimSlogOffset(v))
			}
		}

	default:
		log.Debug().Type("type", value).Msg("unknown logEvent type")
	}

	return "unknown"
}

// levelKeys are the JSON and logfmt keys that hold a level, in priority order.
// severityText/severityNumber are the OpenTelemetry Log Data Model fields.
var levelKeys = []string{
	"@l", "level", "log.level", "severity", "severityText", "severityNumber",
	"lvl",       // log15, zap configs
	"levelname", // Python's logging
	"Level",     // Serilog's JsonFormatter
	"LogLevel",  // .NET's JSON console
	"log_level", "loglevel",
	"@level", // HashiCorp's go-hclog
	"logLevel",
}

// Numeric "level" values: Pino's defaults (10-60) and Monolog's RFC 5424
// levels (100-600). The ranges do not overlap. JSON numbers decode to float64.
var numericLevels = map[float64]string{
	10:  "trace",
	20:  "debug",
	30:  "info",
	40:  "warn",
	50:  "error",
	60:  "fatal",
	100: "debug",
	200: "info",
	250: "info",  // notice
	300: "warn",  // warning
	400: "error", // error
	500: "fatal", // critical
	550: "fatal", // alert
	600: "fatal", // emergency
}

// syslogLevel maps a syslog severity, which GELF writes as its numeric level:
//
//	{"version":"1.1","host":"example.org","short_message":"x","level":3}
//
// See https://go2docs.graylog.org/current/getting_in_log_data/gelf_format.html
func syslogLevel(n float64) string {
	switch n {
	case 0, 1, 2:
		return "fatal"
	case 3:
		return "error"
	case 4:
		return "warn"
	case 5, 6:
		return "info"
	case 7:
		return "debug"
	}
	return ""
}

// otelSeverityLevel maps an OpenTelemetry severityNumber to a canonical level.
// Ranges per https://opentelemetry.io/docs/specs/otel/logs/data-model/#field-severitynumber
func otelSeverityLevel(n float64) string {
	if n != math.Trunc(n) {
		return ""
	}
	switch {
	case n >= 1 && n <= 4:
		return "trace"
	case n >= 5 && n <= 8:
		return "debug"
	case n >= 9 && n <= 12:
		return "info"
	case n >= 13 && n <= 16:
		return "warn"
	case n >= 17 && n <= 20:
		return "error"
	case n >= 21 && n <= 24:
		return "fatal"
	}
	return ""
}

// otelSeverityNumber reads an OTel severityNumber, which arrives as a JSON
// number from JSON logs and as a string from logfmt-style maps (some JSON
// emitters quote it too). Returns "" when it is not a usable severity.
func otelSeverityNumber(v any) string {
	if n, ok := jsonFloat(v); ok {
		return otelSeverityLevel(n)
	}
	if s, ok := v.(string); ok {
		if i, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			return otelSeverityLevel(float64(i))
		}
	}
	return ""
}

// jsonFloat reads a number as container.ParseFields decodes it: a json.Number when
// its text is not what a float64 prints, as in 30.0.
func jsonFloat(v any) (float64, bool) {
	if n, ok := v.(json.Number); ok {
		f, err := n.Float64()
		return f, err == nil
	}
	f, ok := v.(float64)
	return f, ok
}

// otelSeverityText normalizes an OTel severityText. On top of the usual aliases
// it understands the spec's own short names for sub-levels, which append 1-4 to
// the base name: TRACE2, INFO3, WARN4. Returns "unknown" for anything else so
// the caller can fall back to severityNumber.
func otelSeverityText(s string) string {
	if level := normalizeLogLevel(s); level != "unknown" {
		return level
	}
	s = container.StripANSI(s)
	if n := len(s); n > 1 && s[n-1] >= '1' && s[n-1] <= '4' {
		return normalizeLogLevel(s[:n-1])
	}
	return "unknown"
}

// ecsLevel returns the level of an Elastic Common Schema line that nests its keys,
// as Kibana's JSON layout does, or "" when there is none:
//
//	{"@timestamp":"...","message":"...","log":{"level":"ERROR","logger":"plugins.x"}}
func ecsLevel(fields container.Fields[any]) string {
	v, _ := fields.Get("log")
	nested, _ := v.(container.Fields[any])
	level, _ := nested.Get("level")
	if s, ok := level.(string); ok {
		return normalizeLogLevel(s)
	}
	return ""
}

// loguruLevel returns the level of a line Python's Loguru writes with serialize=True,
// or "" when it is not one:
//
//	{"text":"...","record":{"level":{"icon":"❌","name":"ERROR","no":40},"message":"..."}}
//
// See https://loguru.readthedocs.io/en/stable/api/logger.html#record
func loguruLevel(fields container.Fields[any]) string {
	v, _ := fields.Get("record")
	record, _ := v.(container.Fields[any])
	v, _ = record.Get("level")
	level, _ := v.(container.Fields[any])
	v, _ = level.Get("name")
	if s, ok := v.(string); ok {
		return normalizeLogLevel(s)
	}
	return ""
}

// mongoSeverities maps the severity codes of MongoDB's structured logs (4.4 and
// later), where the level sits in a one-letter key:
//
//	{"t":{"$date":"..."},"s":"I","c":"NETWORK","id":22943,"ctx":"listener","msg":"..."}
//
// See https://www.mongodb.com/docs/manual/reference/log-messages/#severity
var mongoSeverities = map[string]string{
	"F": "fatal", "E": "error", "W": "warn", "I": "info",
	"D1": "debug", "D2": "debug", "D3": "debug", "D4": "debug", "D5": "debug",
}

// mongoLevel returns the level of a MongoDB log line, or "unknown". The key "s"
// means other things elsewhere, so the component and context keys that MongoDB
// always writes next to it are required too.
func mongoLevel(fields container.Fields[any]) string {
	severity, _ := fields.Get("s")
	s, _ := severity.(string)
	level, ok := mongoSeverities[s]
	if !ok {
		return "unknown"
	}
	for _, key := range []string{"c", "ctx"} {
		if v, _ := fields.Get(key); v == nil {
			return "unknown"
		}
	}
	return level
}

// isInfoCLEF reports whether fields are a line in Serilog's compact format (CLEF)
// that leaves out the level, which it does for Information:
//
//	{"@t":"2026-12-23T04:10:00.5612345Z","@mt":"Now listening on: {address}","address":"http://[::]:8080"}
//
// See https://github.com/serilog/serilog-formatting-compact#reified-properties
func isInfoCLEF(fields container.Fields[any]) bool {
	_, hasLevel := fields.Get("@l")
	_, hasTime := fields.Get("@t")
	_, hasTemplate := fields.Get("@mt")
	_, hasMessage := fields.Get("@m")
	return !hasLevel && hasTime && (hasTemplate || hasMessage)
}

// trimSlogOffset drops the offset Go's slog writes for a level between its
// named ones: "DEBUG-4", "INFO+2". Only for level fields: in text, "error-404"
// is more than a level.
func trimSlogOffset(level string) string {
	if i := strings.IndexAny(level, "+-"); i > 0 {
		if _, err := strconv.Atoi(level[i:]); err == nil {
			return level[:i]
		}
	}
	return level
}

func normalizeLogLevel(level string) string {
	level = container.StripANSI(level)
	level = strings.ToLower(level)
	if canonical, ok := aliasToCanonical[level]; ok {
		return canonical
	}
	// A level field cannot be prose, so the upper-case-only words count in any
	// case here: zerolog and logrus both have a "panic" level.
	if canonical, ok := upperOnlyLevels[strings.ToUpper(level)]; ok {
		return canonical
	}
	if canonical, ok := taggedOnlyLevels[level]; ok {
		return canonical
	}
	if canonical, ok := fieldOnlyLevels[level]; ok {
		return canonical
	}
	if _, ok := SupportedLogLevels[level]; ok {
		return level
	}
	return "unknown"
}
