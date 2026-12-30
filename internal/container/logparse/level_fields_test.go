package logparse

import (
	"testing"

	"github.com/amir20/dozzle/internal/container"
	"github.com/stretchr/testify/assert"
)

func TestGuessPinoLogLevel(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{`{"level":10,"msg":"trace message"}`, "trace"},
		{`{"level":50.0,"msg":"level as a decimal"}`, "error"},
		{`{"level":20,"msg":"debug message"}`, "debug"},
		{`{"level":30,"time":1788571152988,"pid":1,"hostname":"example","msg":"Service started"}`, "info"},
		{`{"level":40,"msg":"warning message"}`, "warn"},
		{`{"level":50,"msg":"error message"}`, "error"},
		{`{"level":60,"msg":"fatal message"}`, "fatal"},
		{`{"level":30.0}`, "info"},
		{`{"level":35}`, "unknown"},
		{`{"level":30.5}`, "unknown"},
		{`{"level":0}`, "unknown"},
		{`{"level":-10}`, "unknown"},
		{`{"level":70}`, "unknown"},
		{`{"level":null}`, "unknown"},
		{`{"level":true}`, "unknown"},
		{`{"level":"30"}`, "unknown"},
		{`{"severity":30}`, "unknown"},
		{`{"@l":30}`, "unknown"},
		{`{"log.level":30}`, "unknown"},
		{`{"@l":"error","level":30}`, "error"},
		{`{"level":30,"severity":"error"}`, "info"},
		{`{"level":35,"severity":"warn"}`, "warn"},
		{`{"level":"panic","msg":"zerolog panic"}`, "fatal"},
		// Monolog (issue #5716)
		{`{"message":"Matched route","level":100,"level_name":"DEBUG","channel":"request"}`, "debug"},
		{`{"message":"x","level":200,"level_name":"INFO"}`, "info"},
		{`{"message":"x","level":250,"level_name":"NOTICE"}`, "info"},
		{`{"message":"x","level":300,"level_name":"WARNING"}`, "warn"},
		{`{"message":"x","level":400,"level_name":"ERROR"}`, "error"},
		{`{"message":"x","level":500,"level_name":"CRITICAL"}`, "fatal"},
		{`{"message":"x","level":550,"level_name":"ALERT"}`, "fatal"},
		{`{"message":"x","level":600,"level_name":"EMERGENCY"}`, "fatal"},
		{`{"level":150}`, "unknown"},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			// Exercise the same JSON decoding path as container logs.
			event := createEvent("2026-09-05T00:00:00Z "+test.input, container.STDOUT)
			if event.Type != container.LogTypeComplex {
				t.Fatalf("Expected JSON log event, got %v", event.Type)
			}
			if actual := guessLogLevel(event); actual != test.expected {
				t.Errorf("Expected %s, got %s", test.expected, actual)
			}
		})
	}
}

func TestGuessMongoLogLevel(t *testing.T) {
	// Lines in the format mongod and mongos write to stdout since 4.4.
	line := func(severity string) string {
		return `{"t":{"$date":"2026-12-23T04:10:00.561+00:00"},"s":"` + severity + `","c":"NETWORK","id":22943,"ctx":"listener","svc":"R","msg":"Connection accepted"}`
	}
	tests := []struct {
		input    string
		expected string
	}{
		{line("F"), "fatal"},
		{line("E"), "error"},
		{line("W"), "warn"},
		{line("I"), "info"},
		{line("D1"), "debug"},
		{line("D5"), "debug"},
		{line("X"), "unknown"},
		// "s" alone is too short to mean a severity in other JSON logs.
		{`{"s":"E","msg":"not MongoDB"}`, "unknown"},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			event := createEvent("2026-12-23T04:10:00Z "+test.input, container.STDOUT)
			if actual := guessLogLevel(event); actual != test.expected {
				t.Errorf("Expected %s, got %s", test.expected, actual)
			}
		})
	}
}

func TestGuessCLEFLogLevel(t *testing.T) {
	// CompactJsonFormatter writes @mt, RenderedCompactJsonFormatter writes @m.
	tests := []struct {
		input    string
		expected string
	}{
		{`{"@t":"2026-12-23T04:10:00.5612345Z","@mt":"Now listening on: {address}","address":"http://[::]:8080"}`, "info"},
		{`{"@t":"2026-12-23T04:10:00.5612345Z","@m":"Application started","@i":"dcaefe54"}`, "info"},
		{`{"@t":"2026-12-23T04:10:00.5612345Z","@mt":"Request failed","@l":"Error"}`, "error"},
		{`{"@t":"2026-12-23T04:10:00.5612345Z","@mt":"Cache miss","@l":"Debug"}`, "debug"},
		// A property of the message is not the level.
		{`{"@t":"2026-12-23T04:10:00.5612345Z","@mt":"Log level set to {Level}","Level":"Error"}`, "info"},
		// An unknown level is not the same as no level.
		{`{"@t":"2026-12-23T04:10:00.5612345Z","@mt":"Custom","@l":"Audit"}`, "unknown"},
		{`{"@t":"2026-12-23T04:10:00.5612345Z","@l":30,"@mt":"Custom"}`, "unknown"},
		{`{"@t":"2026-12-23T04:10:00.5612345Z","msg":"not CLEF"}`, "unknown"},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			event := createEvent("2026-12-23T04:10:01Z "+test.input, container.STDOUT)
			if actual := guessLogLevel(event); actual != test.expected {
				t.Errorf("Expected %s, got %s", test.expected, actual)
			}
		})
	}
}

func TestGuessOtelLogLevel(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		// severityText follows the OpenTelemetry Log Data Model.
		{`{"severityNumber":17.0,"body":"number as a decimal"}`, "error"},
		{`{"severityText":"TRACE","body":"trace message"}`, "trace"},
		{`{"severityText":"DEBUG","body":"debug message"}`, "debug"},
		{`{"severityText":"INFO","body":"info message"}`, "info"},
		{`{"severityText":"WARN","body":"warn message"}`, "warn"},
		{`{"severityText":"ERROR","body":"error message"}`, "error"},
		{`{"severityText":"FATAL","body":"fatal message"}`, "fatal"},
		{`{"severityText":"information","body":"lower case"}`, "info"},
		{`{"severityText":"bogus","body":"not a level"}`, "unknown"},
		// OTel short names for sub-levels append 1-4 to the base name.
		{`{"severityText":"TRACE2"}`, "trace"},
		{`{"severityText":"DEBUG3"}`, "debug"},
		{`{"severityText":"INFO4"}`, "info"},
		{`{"severityText":"WARN2"}`, "warn"},
		{`{"severityText":"ERROR3"}`, "error"},
		{`{"severityText":"FATAL4"}`, "fatal"},
		{`{"severityText":"INFO5"}`, "unknown"},
		// A severityText we cannot map falls back to severityNumber.
		{`{"severityText":"WARN2","severityNumber":14}`, "warn"},
		{`{"severityText":"Notice","severityNumber":9}`, "info"},
		{`{"severityText":"","severityNumber":17}`, "error"},
		{`{"severityText":"bogus","severityNumber":0}`, "unknown"},
		{`{"severityText":42,"severityNumber":21}`, "fatal"},
		// severityNumber ranges per the OTel spec.
		{`{"severityNumber":1}`, "trace"},
		{`{"severityNumber":4}`, "trace"},
		{`{"severityNumber":5}`, "debug"},
		{`{"severityNumber":8}`, "debug"},
		{`{"severityNumber":9}`, "info"},
		{`{"severityNumber":12}`, "info"},
		{`{"severityNumber":13}`, "warn"},
		{`{"severityNumber":16}`, "warn"},
		{`{"severityNumber":17}`, "error"},
		{`{"severityNumber":20}`, "error"},
		{`{"severityNumber":21}`, "fatal"},
		{`{"severityNumber":24}`, "fatal"},
		{`{"severityNumber":0}`, "unknown"},
		{`{"severityNumber":25}`, "unknown"},
		{`{"severityNumber":-5}`, "unknown"},
		{`{"severityNumber":9.5}`, "unknown"},
		{`{"severityNumber":"17"}`, "error"},
		{`{"severityNumber":"nope"}`, "unknown"},
		{`{"severityNumber":true}`, "unknown"},
		// Existing keys keep their priority over the OTel fields.
		{`{"level":30,"severityText":"ERROR"}`, "info"},
		{`{"level":50,"severityNumber":9}`, "error"},
		{`{"severity":"warn","severityText":"ERROR"}`, "warn"},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			// Exercise the same JSON decoding path as container logs.
			event := createEvent("2026-09-05T00:00:00Z "+test.input, container.STDOUT)
			if event.Type != container.LogTypeComplex {
				t.Fatalf("Expected JSON log event, got %v", event.Type)
			}
			if actual := guessLogLevel(event); actual != test.expected {
				t.Errorf("Expected %s, got %s", test.expected, actual)
			}
		})
	}
}

func TestGuessLevelKeys(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{`{"lvl":"error","msg":"x"}`, "error"},
		{`lvl=warn msg="log15 or go-kit"`, "warn"},
		{`t=2026-12-23T07:00:00+0000 lvl=eror msg=log15`, "error"},
		{`{"lvl":"eror","msg":"log15"}`, "error"},
		{`{"levelname":"CRITICAL","message":"python"}`, "fatal"},
		{`{"Timestamp":"2026-12-23T07:00:00Z","Level":"Information","MessageTemplate":"serilog"}`, "info"},
		{`{"EventId":1,"LogLevel":"Error","Category":"App","Message":"dotnet"}`, "error"},
		{`{"log_level":"debug"}`, "debug"},
		{`{"loglevel":"warn"}`, "warn"},
		// go-hclog, as in Terraform's -json output.
		{`{"@level":"info","@message":"Terraform 0.15.4","@module":"terraform.ui"}`, "info"},
		{`{"@level":"error","@message":"x","@module":"terraform.ui"}`, "error"},
		{`{"timestamp":"2026-10-30T10:33:19.426Z","logLevel":"error","serviceName":"x","message":"Getting form"}`, "error"},
		// Kibana's JSON layout, which nests the ECS keys.
		{`{"@timestamp":"2026-12-25T10:00:00.000Z","message":"x","log":{"level":"ERROR","logger":"plugins.x"},"process":{"pid":7}}`, "error"},
		{`{"@timestamp":"2026-12-25T10:00:00.000Z","message":"error: x","log":{"level":"INFO","logger":"plugins.x"}}`, "info"},
		{`{"level":"info","log":{"level":"ERROR"}}`, "info"},
		{`{"log":"error","message":"x"}`, "unknown"},
		{`{"log":{"level":3},"message":"x"}`, "unknown"},
		// Loguru with serialize=True, which nests the level in the record.
		{`{"text":"x\n","record":{"exception":null,"level":{"icon":"❌","name":"ERROR","no":40},"message":"x"}}`, "error"},
		{`{"text":"error: x\n","record":{"exception":null,"level":{"icon":"⚠️","name":"WARNING","no":30},"message":"error: x"}}`, "warn"},
		{`{"text":"x\n","record":{"exception":null,"level":{"icon":"✅","name":"SUCCESS","no":25},"message":"x"}}`, "info"},
		{`{"level":"info","record":{"level":{"name":"ERROR"}}}`, "info"},
		{`{"record":{"level":3},"message":"x"}`, "unknown"},
		{`{"record":"error","message":"x"}`, "unknown"},
		// The established keys keep their priority.
		{`{"LogLevel":"Error","level":"info"}`, "info"},
		{`{"Level":"5","player":"x"}`, "unknown"},
		// GELF: the level is a syslog severity.
		{`{"version":"1.1","host":"example.org","short_message":"A short message","level":1,"_some_info":"foo"}`, "fatal"},
		{`{"version":"1.1","host":"foo","short_message":"x","level":3}`, "error"},
		{`{"version":"1.1","host":"host","short_message":"A Message","timestamp":1490637666,"level":4}`, "warn"},
		{`{"version":"1.1","host":"foo","timestamp":1771349856.12,"level":6,"short_message":"error: x"}`, "info"},
		{`{"version":"1.1","host":"foo","short_message":"x","level":7}`, "debug"},
		{`{"version":"1.1","host":"example.org","short_message":"A short message","level":"DEBUG"}`, "debug"},
		{`{"version":"1.1","host":"foo","short_message":"x","level":50}`, "error"},
		{`{"level":3,"msg":"not gelf"}`, "unknown"},
		// slog levels between the named ones.
		{`{"level":"DEBUG-4","msg":"x"}`, "debug"},
		{`{"level":"ERROR+4","msg":"x"}`, "error"},
		{`time=2026-12-23T07:00:00Z level=INFO+2 msg=x`, "info"},
		{`{"level":"info-ish"}`, "unknown"},
		// zap's DPanic, which panics in development builds.
		{`{"level":"dpanic","ts":1766473200.5,"caller":"main.go:12","msg":"x"}`, "fatal"},
		{`level=dpanic msg=x`, "fatal"},
		// winston's npm levels count as a level field.
		{`{"level":"http","message":"GET /api/users 200 12ms"}`, "info"},
		{`{"level":"silly","message":"cache lookup key=user:1"}`, "trace"},
		{`level=http msg=x`, "info"},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			line := ts + test.input
			event := createEvent(line, container.STDOUT)
			assert.Equal(t, container.LogTypeComplex, event.Type)
			assert.Equal(t, test.expected, guessLogLevel(event))
			assertErrorLineAgrees(t, line)
		})
	}
}

func TestNormalizeWinstonNpmLevels(t *testing.T) {
	assert.Equal(t, "info", normalizeLogLevel("http"))
	assert.Equal(t, "trace", normalizeLogLevel("silly"))
	assert.Equal(t, "unknown", guessFromString("http server is silly"))

	// A leading "http" before JSON is part of the message, not a level field.
	data, ok := parsePrefixedJSON(`http {"port":80}`, 0)
	assert.True(t, ok)
	_, found := data.Get("level")
	assert.False(t, found)
}
