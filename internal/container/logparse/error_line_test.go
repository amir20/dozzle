package logparse

import (
	"testing"

	"github.com/amir20/dozzle/internal/container"
	"github.com/stretchr/testify/assert"
)

const ts = "2026-10-02T15:04:12.502114Z "

// Every shape the level guesser recognizes, at error and fatal and at levels
// that are neither. IsErrorLine must agree with the full guess on all of them:
// its prefilter may only ever skip lines the guess would not call an error.
var errorLineCorpus = []string{
	"ERROR: Something went wrong",
	"error: lowercase prefix",
	"2024-05-27T10:17:22.125+0200	error	VictoriaMetrics/lib/storage/storage.go:20	cannot open file",
	"ERR something",
	"FAIL: test suite",
	"FATAL: out of memory",
	"CRIT disk full",
	"CRITICAL disk full",
	"SEVERE: connection lost",
	"E0806 14:55:55.980915       1 fsHandler.go:121] failed to collect",
	"F0806 14:55:55.980915       1 main.go:1] fatal",
	"E20250211 04:32:53.433494   449 raft_server.cpp:181] Unable to resolve host",
	"F20250211 04:32:53.433494   449 main.cpp:1] glog with the year",
	"E0000 00:00:1798671303.151907   16887 ssl_transport_security.cc:755] Could not load any root certificate.",
	"[2026-09-28 09:58:00.046 ERR] [MalwareBlocker] Error creating",
	"[09:58:00 FTL] Shutting down",
	"[ERROR] bracketed",
	"[ error ] spaced bracket",
	"[E] single letter",
	"[F] single letter fatal",
	"› ✖  error     consola style",
	"Zigbee2MQTT:error 2026-10-02 failed",
	"::ERROR:: tagged",
	`2025-01-07 15:40:15,784 LL="ERROR" some message`,
	"Some test with error-test",
	"request failed with error: boom",
	"123 ERROR foo",
	`{"level":"error","msg":"json"}`,
	`{"level":50,"msg":"pino error"}`,
	`{"level":60,"msg":"pino fatal"}`,
	`{"level":50.0,"msg":"pino error as a decimal"}`,
	`{"severityNumber":17.0,"body":"otel number as a decimal"}`,
	`{"version":"1.1","host":"example.org","short_message":"gelf","level":3}`,
	`{"version":"1.1","host":"example.org","short_message":"gelf alert","level":1}`,
	`{"level": 50,"msg":"spaced pino"}`,
	`{"message":"boom","level":400,"level_name":"ERROR"}`,
	`{"msg":"no level_name","level":400}`,
	`{"message":"down","level":550,"level_name":"ALERT"}`,
	`{"message":"db","level": 500,"level_name":"CRITICAL"}`,
	`{"severity":"CRITICAL","msg":"x"}`,
	`{"severityText":"ERROR","body":"otel"}`,
	`{"severityNumber":17,"body":"otel number"}`,
	`{"severityNumber":21,"body":"otel fatal number"}`,
	`{"@l":"Error","@m":"serilog compact"}`,
	"level=error msg=logfmt",
	`2026-10-02T15:04:12Z E! [outputs.http] received status code: 400. body: {"message":"bad"}`,
	"2022-02-26T23:03:30Z E! [inputs.ping] host 2001:db8::1: ping6: illegal option -- x",
	`[safeline-tengine] level=ERROR msg="exec cmd failed" module=client`,
	`grafana_1   | t=2019-04-16T08:08:32+0000 lvl=eror msg="Server shutdown" logger=server`,
	"\x1b[31mERROR\x1b[0m colored",
	"[\x1b[31mE\x1b[0m] colored letter",
	"\x1b[31mE0806 14:55:55.980915       1 fsHandler.go:121] colored klog",
	"2026-12-25T00:30:00Z E0806 14:55:55.980915       1 fsHandler.go:121] klog after a timestamp",
	"[E 261224 18:28:39 web:1871] Uncaught exception GET /",
	"[C 2026-12-24 18:28:39.123 ServerApp] Bad config encountered",
	"PANIC:  could not locate a valid checkpoint record",
	"Traceback (most recent call last):",
	`Exception in thread "main" java.lang.RuntimeException: x`,
	"panic: boom",
	"thread 'main' (55204075) panicked at m.rs:1:156:",
	"2026.12.24 07:00:01.123456 [ 42 ] {a1b2c3} <Error> TCPHandler: Code: 60. DB::Exception: no such table",
	"2026.12.24 07:00:03.123456 [ 7 ] {} <Fatal> Application: shutting down",
	"2026.12.24 07:00:00.123456 [ 1 ] {} <Information> Application: starting up",
	"2026-12-25 00:30:00,124 ERRO unable to clear log directory",
	"2026-12-25 00:30:00,128 DEBG 'listener_00' stderr output:",
	"npm ERR! code ELIFECYCLE",
	`npm error Missing script: "nope"`,
	"ERRO[0000] failed to start listener",
	"FATA[0001] cannot open database",
	"2026-10-08 19:37:00.681 UTC [61] PANIC:  could not write to file",
	`{"level" : 50,"msg":"spaced colon pino"}`,
	"{\"level\":\t50,\"msg\":\"tab pino\"}",
	"worker\tjob done\t{\"level\":50}",
	" {\"level\":50,\"msg\":\"leading space pino\"}",
	`{"t":{"$date":"2026-12-23T04:10:00.561+00:00"},"s":"E",  "c":"STORAGE",  "id":22435,   "ctx":"thread1","msg":"WiredTiger message"}`,
	`{"t":{"$date":"2026-12-23T04:10:00.561+00:00"},"s":"F",  "c":"CONTROL",  "id":20573,   "ctx":"initandlisten","msg":"Wrong mongod version"}`,
	`{"s": "E", "c": "STORAGE", "ctx": "thread1", "msg": "WiredTiger message"}`,
	`{"s" : "F", "c": "CONTROL", "ctx": "initandlisten", "msg": "Wrong mongod version"}`,
	`{"s": "I", "c": "NETWORK", "ctx": "listener", "msg": "Connection accepted"}`,
	`{"s": "E", "msg": "not a MongoDB log"}`,
	`{"text":"x\n","record":{"exception":null,"level":{"icon":"☠️","name":"CRITICAL","no":50},"message":"x"}}`,
	"nginx: [emerg] host not found in upstream \"app\"",
	"2026/12/23 06:00:00 [alert] 1#1: worker process 7 exited on signal 11",
	"[EMERGENCY] shutting down",
	"level=emerg msg=logfmt",
	`{"severity":"ALERT","msg":"x"}`,
	`{"severity":"EMERGENCY","msg":"x"}`,
	"[2026-12-23 07:00:00] production.ERROR: Order 42 failed",
	"[2026-12-23T07:00:00.123456+00:00] app.ALERT: Disk almost full [] []",
	"[2026-12-23 07:00:00] production.EMERGENCY: Database is down",
	"[2026-10-02 15:04:12] production.EMERGENCY: Database is down {\"code\":2002}",
	// Not errors.
	"[INFO] [alert] rule evaluated",
	"sending alert: disk usage",
	"[2026-12-23 07:00:00] production.INFO: retrying after error: timeout",
	"An alert was sent to the emergency contact",
	"INFO: all good",
	"WARN: careful",
	"[W] warn letter",
	"I0806 14:55:55.980915       1 main.go:1] info",
	"GET /v1/orders 200 18ms",
	`{"level":30,"msg":"pino info"}`,
	`{"level":40,"msg":"pino warn"}`,
	"worker\tjob done\t{\"level\":30}",
	`{"message":"slow","level":300,"level_name":"WARNING"}`,
	`{"severityNumber":9,"body":"otel info"}`,
	`{"t":{"$date":"2026-12-23T04:10:00.561+00:00"},"s":"I",  "c":"NETWORK",  "id":22943,   "ctx":"listener","msg":"Connection accepted"}`,
	"level=info msg=logfmt",
	"",
}

func TestIsErrorLineAgreesWithGuess(t *testing.T) {
	for _, message := range errorLineCorpus {
		t.Run(message, func(t *testing.T) {
			assertErrorLineAgrees(t, ts+message)
		})
	}
}

// assertErrorLineAgrees fails when mayBeError rules out a line the guesser reads as an error.
func assertErrorLineAgrees(t *testing.T, line string) {
	t.Helper()
	level := guessLogLevel(createEvent(line, container.STDOUT))
	want := level == "error" || level == "fatal"
	assert.Equal(t, want, IsErrorLine(line, container.STDOUT), "guessed level %q", level)
}

// A level word added to the guesser but not to mayBeError would be missing from
// the histogram's error count.
func TestMayBeErrorKnowsEveryAlias(t *testing.T) {
	for _, words := range []map[string]string{aliasToCanonical, upperOnlyLevels, taggedOnlyLevels} {
		for word, level := range words {
			if level == "error" || level == "fatal" {
				assert.True(t, mayBeError(ts+"["+word+"] x"), word)
			}
		}
	}
}

func TestMayBeErrorRejectsPlainLines(t *testing.T) {
	for _, message := range []string{
		"GET /v1/orders?page=2 200 18ms",
		"pool stats active=8 idle=12 waiting=0",
		"INFO request handled path=/v1/orders/1 status=200",
		`{"level":30,"msg":"ok"}`,
		`{"level" : 30,"msg":"ok"}`,
		`{"s": "I", "c": "NETWORK", "ctx": "listener"}`,
	} {
		assert.False(t, mayBeError(ts+message), message)
	}
}

func BenchmarkIsErrorLine(b *testing.B) {
	plain := ts + "INFO request handled path=/v1/orders/123456 status=200 duration=12ms user=abcdef123456"
	b.Run("plain", func(b *testing.B) {
		for b.Loop() {
			IsErrorLine(plain, container.STDOUT)
		}
	})
	b.Run("guessed", func(b *testing.B) {
		for b.Loop() {
			guessLogLevel(createEvent(plain, container.STDOUT))
		}
	})
}
