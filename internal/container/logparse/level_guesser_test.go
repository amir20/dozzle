package logparse

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amir20/dozzle/internal/container"
)

func TestGuessLogLevel(t *testing.T) {
	var nilOrderedMap container.Fields[any]
	tests := []struct {
		input    any
		expected string
	}{
		{"2024/12/30 12:21AM INF this is a test", "info"},
		{"2025-01-07 22:00:08,059: DEBUG/MainProcess TaskPool: ", "debug"},
		{"Some test with error-test", "error"},
		{"2024-12-30T17:43:16Z DBG loggging debug from here", "debug"},
		{"2025-01-07 15:40:15,784 LL=\"ERROR\" some message", "error"},
		{"2025-01-07 15:40:15,784 LL=\"WARN\" some message", "warn"},
		{"2025-01-07 15:40:15,784 LL=\"INFO\" some message", "info"},
		{"2025-01-07 15:40:15,784 LL=\"DEBUG\" some message", "debug"},
		{"ERROR: Something went wrong", "error"},
		{"WARN: Something might be wrong", "warn"},
		{"INFO: Something happened", "info"},
		{"debug: Something happened", "debug"},
		{"debug Something happened", "debug"},
		{"TRACE: Something happened", "trace"},
		{"FATAL: Something happened", "fatal"},
		// ASP.NET Core console formatter.
		{"fail: Microsoft.AspNetCore.Server.Kestrel[13]", "error"},
		{"crit: Microsoft.Hosting.Lifetime[0]", "fatal"},
		{"dbug: Microsoft.AspNetCore.Routing[1]", "debug"},
		{"trce: Microsoft.AspNetCore.Hosting[2]", "trace"},
		{"2025-01-07 12:00:00 [FAIL] check", "error"},
		{"Connection failed: timeout", "unknown"},
		{"INFO: entering fail-safe mode", "info"},
		{"[ERROR] Something went wrong", "error"},
		{"[error] Something went wrong", "error"},
		{"[ ERROR ] Something went wrong", "error"},
		{"[error] Something went wrong", "error"},
		{"[test] [error] Something went wrong", "error"},
		{"[foo] [ ERROR] Something went wrong", "error"},
		{"123 ERROR Something went wrong", "error"},
		{"123 Something went wrong", "unknown"},
		{"DBG Something went wrong", "debug"},
		{"DBG with more error=msg", "debug"},
		{"inf Something went wrong", "info"},
		{"crit: Something went wrong", "fatal"},
		{"[21:01:45] [WRN] this is a test", "warn"},
		// Serilog default template: timestamp and level share one bracket.
		{"[2026-09-28 09:58:00.046 ERR] [MalwareBlocker] [Radarr] Error creating download service for qBittorrent", "error"},
		{"[09:58:00 INF] Starting up", "info"},
		{"[09:58:00 WRN] Retrying", "warn"},
		{"[2026-09-28 09:58:00.046 +00:00 DBG] handler started", "debug"},
		{"[09:58:00 FTL] Shutting down", "fatal"},
		{"[09:58:00 VRB] tick", "trace"},
		// Zerolog's console writer.
		{"7:00AM TRC tick", "trace"},
		{"7:00AM FTL cannot start", "fatal"},
		{"7:00AM PNC boom", "fatal"},
		{"7:00AM INF FTL started", "info"},
		{container.Fields[any]{
			{Key: "@l", Value: "FTL"},
		}, "fatal"},
		// Pi-hole's engine is called FTL.
		{"2026-12-23 07:00:00.123 CET [58] INFO: FTL branch: master", "info"},
		{"2026-12-23 07:00:00.123 CET [58] INFO: ########## FTL started on pihole! ##########", "info"},
		{"payment sent via PNC bank", "unknown"},
		{"TRC-20 token", "unknown"},
		// Minecraft: the thread name and the level share a bracket.
		{"[07:00:00] [Server thread/INFO]: Done (3.2s)! For help, type \"help\"", "info"},
		{"[07:00:00] [Server thread/WARN]: Can't keep up! Is the server overloaded?", "warn"},
		{"[07:00:00] [Worker-Main-1/ERROR]: Failed to load chunk", "error"},
		{"[23Dec2026 07:00:00.123] [main/INFO] [mixin/]: error: compatibility level set", "info"},
		{"[07:00:00] [Server thread/INFO]: [WARN] said a plugin", "info"},
		{"[deploy] [see docs/ERROR] for help", "unknown"},
		{"[Connection error] retrying", "unknown"},
		// Asterisk: the level is glued to the thread id, plus the call id when there is one.
		{"[2026-10-25 06:44:27] ERROR[1]: res_config_ldap.c:1769 load_module: Cannot load LDAP RealTime driver.", "error"},
		{"[2026-10-25 06:44:27] WARNING[1]: res_odbc.c:577 load_odbc_config: Unable to load config file res_odbc.conf", "warn"},
		{"[2026-10-25 06:44:27] NOTICE[1]: res_statsd.c:399 load_module: Could not load statsd config; using defaults", "info"},
		{"[2026-10-25 06:44:27] DEBUG[871]: res_pjsip_session.c:4027 new_invite: Call is being authenticated", "debug"},
		{"[2026-10-25 07:12:03] WARNING[2271][C-0000000a]: chan_pjsip.c:2567 request: Failed to authenticate, error 401", "warn"},
		{"[Oct 25 06:44:27] ERROR[1]: config_options.c:710 aco_process_config: Unable to load config file 'statsd.conf'", "error"},
		{"[2026-10-25 06:44:28]     -- Reloading module 'extconfig' (Configuration)", "unknown"},
		// ClickHouse: dotted date, thread id, query id in braces, level in angle brackets.
		{"2026.12.24 07:00:00.123456 [ 1 ] {} <Information> Application: starting up", "info"},
		{"2026.12.24 07:00:01.123456 [ 42 ] {a1b2c3} <Error> TCPHandler: Code: 60. DB::Exception: Table default.foo does not exist", "error"},
		{"2026.12.24 07:00:02.123456 [ 1 ] {} <Warning> DNSResolver: Cannot resolve host", "warn"},
		{"2026.12.24 07:00:03.123456 [ 7 ] {} <Fatal> Application: shutting down", "fatal"},
		{"2026.12.24 07:00:04.123456 [ 9 ] {q1} <Debug> executeQuery: SELECT 1", "debug"},
		{"2026.12.24 07:00:05.123456 [ 9 ] {q1} <Trace> ContextAccess: Access granted", "trace"},
		{"the <error> element is not a log level", "unknown"},
		// supervisord writes four-letter level codes after a comma-millis timestamp.
		{"2026-12-25 00:30:00,123 CRIT Running without any HTTP authentication checking", "fatal"},
		{"2026-12-25 00:30:00,124 ERRO unable to clear log directory", "error"},
		{"2026-12-25 00:30:00,125 WARN received SIGTERM indicating exit request", "warn"},
		{"2026-12-25 00:30:00,126 INFO supervisord started with pid 27347", "info"},
		{"2026-12-25 00:30:00,127 INFO spawned: 'listener_00' with pid 27349, retrying after error: timeout", "info"},
		{"2026-12-25 00:30:00,128 DEBG 'listener_00' stderr output:", "debug"},
		{"2026-12-25 00:30:00,129 TRAC XML-RPC request received", "trace"},
		{"2026-12-25 00:30:00,130 BLAT read event caused by <POutputDispatcher>", "trace"},
		// The codes only count in upper case: "erro" is Portuguese for an error.
		{"erro de conexao com o banco de dados", "unknown"},
		// logrus cuts levels to four letters on a TTY and glues on the elapsed
		// seconds, or the full timestamp.
		{"\x1b[31mERRO\x1b[0m[0000] failed to start listener                    ", "error"},
		{"FATA[0001] cannot open database", "fatal"},
		{"PANI[0001] cannot continue", "fatal"},
		{"DEBU[0001] loading config", "debug"},
		{"TRAC[0001] entering handler", "trace"},
		{"INFO[0002] retrying after error: timeout", "info"},
		{"ERRO[2026-12-25T00:30:00Z] failed to start listener", "error"},
		// klog / glog format used across the Kubernetes toolchain
		{"E0806 14:55:55.980915       1 fsHandler.go:121] failed to collect filesystem stats", "error"},
		{"W0806 14:54:52.068675       1 info.go:52] Couldn't collect info from any of the files", "warn"},
		{"I0808 13:37:10.853121       1 cadvisor.go:182] Starting cAdvisor version: v0.60.5", "info"},
		{"F0806 14:55:55.980915       1 main.go:10] exiting", "fatal"},
		// glog with the year, from Typesense
		{"E20250211 04:32:53.433494   449 raft_server.cpp:181] Unable to resolve host: typesense-node1.dns.podman", "error"},
		{"I20240924 01:56:39.738929   331 raft_server.cpp:658] on_snapshot_load", "info"},
		{"I20240924 01:56:39.738929   331 raft_server.cpp:658] retrying after error: timeout", "info"},
		{"E20250211 is not a glog line", "unknown"},
		{"E202502 04:32:53.433494 is not one either", "unknown"},
		// Abseil before absl::InitializeLog(), from gRPC and TensorFlow in Python
		{"E0000 00:00:1798671303.151907   16887 ssl_transport_security.cc:755] Could not load any root certificate.", "error"},
		{"I0000 00:00:1798671287.306466   16807 port.cc:153] oneDNN custom operations are on. You may see slightly different numerical results due to floating-point round-off errors from different computation orders.", "info"},
		{"E0000 00:00:17986713 is not one either", "unknown"},
		// the level letter must be glued to a full klog timestamp, not just any capital
		{"E0806 is not a klog line", "unknown"},
		{"Warning0806 14:55:55.980915 not klog either", "warn"},
		// Tornado's format, which Jupyter uses too
		{"[E 261224 18:28:39 web:1871] Uncaught exception GET /", "error"},
		{"\x1b[33m[W 2026-12-24 18:28:39.123 ServerApp]\x1b[m 404 GET /api/x", "warn"},
		{"[I 18:28:39.123 NotebookApp] Serving notebooks", "info"},
		{"[D 261224 18:28:39 autoreload:1] error: is only a word here", "debug"},
		{"[C 2026-12-24 18:28:39.123 ServerApp] Bad config encountered", "fatal"},
		{"[I 3 of 5] not a time", "unknown"},
		// Redis and Valkey write the level as one character after the pid,
		// role letter and timestamp: . debug, - verbose, * notice, # warning.
		// Verbose and notice both sit at info, as in their syslog mapping.
		{"1:M 25 Dec 2026 07:30:00.123 * Ready to accept connections tcp", "info"},
		{"1:M 25 Dec 2026 07:30:00.124 * DB loaded from disk: 0.001 seconds", "info"},
		{"123:S 25 Dec 2026 07:30:00.125 - Accepted 127.0.0.1:6379", "info"},
		{"124:C 25 Dec 2026 07:30:00.126 * RDB: 0 MB of memory used by copy-on-write", "info"},
		{"1:M 25 Dec 2026 07:30:00.127 . error: is only a word here", "debug"},
		{"1:M 25 Dec 2026 07:30:00.128 # Could not create server TCP listening socket *:6379: bind: Address already in use", "warn"},
		{"125:X 25 Dec 2026 07:30:00.129 # +sdown master mymaster 127.0.0.1 6379", "warn"},
		// Valkey can also stamp the same header in ISO 8601 or epoch millis.
		{"1:M 2026-12-25T07:30:00.123+08:00 * Ready to accept connections tcp", "info"},
		{"1:M 1766629800123 # WARNING: The TCP backlog setting of 511 cannot be enforced", "warn"},
		{"1:Q 25 Dec 2026 07:30:00.123 * not a Redis role", "unknown"},
		{"1:M 25 Dec 2026 07:30:00.123 ? not a Redis level", "unknown"},
		{"2026-01-05 12:13:24,566 - retry.api                        (7fd8ad34eb30) :  WARNING (api:40) - HTTPSConnectionPool(host='podnapisi.net', port=443): Max retries exceeded", "warn"},
		{"2026-01-05 08:21:16,511 - root                             (7fd8bf822b30) :  INFO (get_providers:408) - Throttling podnapisi for 10 minutes", "info"},
		{container.Fields[string]{
			{Key: "key", Value: "value"},
			{Key: "level", Value: "info"},
		}, "info"},
		{container.Fields[any]{
			{Key: "key", Value: "value"},
			{Key: "level", Value: "info"},
		}, "info"},
		{container.Fields[string]{
			{Key: "key", Value: "value"},
			{Key: "severity", Value: "info"},
		}, "info"},
		{container.Fields[any]{
			{Key: "key", Value: "value"},
			{Key: "severity", Value: "info"},
		}, "info"},
		{container.Fields[string]{
			{Key: "severityText", Value: "ERROR"},
		}, "error"},
		{container.Fields[string]{
			{Key: "severityNumber", Value: "17"},
		}, "error"},
		{container.Fields[string]{
			{Key: "severityNumber", Value: "not-a-number"},
		}, "unknown"},
		{container.Fields[string]{
			{Key: "severityText", Value: "WARN2"},
		}, "warn"},
		{container.Fields[string]{
			{Key: "severityText", Value: "Notice"},
			{Key: "severityNumber", Value: "9"},
		}, "info"},
		{container.Fields[string]{
			{Key: "key", Value: "value"},
			{Key: "@l", Value: "info"},
		}, "info"},
		{container.Fields[any]{
			{Key: "key", Value: "value"},
			{Key: "@l", Value: "debug"},
		}, "debug"},
		{container.Fields[string]{
			{Key: "@l", Value: "error"},
			{Key: "@t", Value: "2024-01-01T00:00:00Z"},
		}, "error"},
		// Zigbee2MQTT-style: bracketed timestamp + " <level>:" inside the line.
		{"[2025-12-22 12:00:00] info: 	z2m: started", "info"},
		{"[2025-12-22 12:00:00] warn: 	z2m: queue full", "warn"},
		{"[2025-12-22 12:00:00] error: 	z2m: connection failed", "error"},
		{"[2025-12-22 12:00:00] debug: 	z2m: handling message", "debug"},
		// "<tag>:<level> " style (no space before the colon).
		{"Zigbee2MQTT:info  2025-12-22 12:00:00: started", "info"},
		{"Zigbee2MQTT:warn  2025-12-22 12:00:00: queue full", "warn"},
		{"Zigbee2MQTT:error  2025-12-22 12:00:00: failure", "error"},
		// SABnzbd-style: "::" delimited level after a comma-millis timestamp.
		{"2026-08-22 21:29:25,119::INFO::[newswrapper:229] Connecting 1@news.newshosting.com finished", "info"},
		{"2026-08-22 21:29:25,119::ERROR::[newswrapper:229] Connecting 1@news.newshosting.com failed", "error"},
		{"2026-08-22 21:29:25,119::WARNING::[newswrapper:229] Connecting slowly", "warn"},
		{"2026-08-22 21:29:25,119::DEBUG::[newswrapper:229] Connecting", "debug"},
		// Nginx Proxy Manager / signale: "[tag] \u203a <symbol>  <level>  message".
		{"[8/21/2026] [9:58:28 PM] [SSL      ] \u203a \u2139  info      Renewing SSL certs expiring within 30 days ...", "info"},
		{"[8/22/2026] [12:58:28 AM] [Nginx    ] \u203a \u26a0  warning   Reloading Nginx", "warn"},
		{"[8/22/2026] [12:58:28 AM] [SSL      ] \u203a \u2716  error     Renew failed", "error"},
		{"[8/22/2026] [12:58:28 AM] [SSL      ] \u203a \u2139  info      Fetch failed with error: timeout", "info"},
		// Pipe-delimited
		{"2024-01-01 12:00:00 | ERROR | something went wrong", "error"},
		{"2024-01-01 12:00:00 | INFO | starting up", "info"},
		{"app INFO| starting up", "info"},
		// Single-letter bracket levels
		{"[I] starting up", "info"},
		{"[E] something went wrong", "error"},
		{"[W] something might be wrong", "warn"},
		{"[D] debugging info", "debug"},
		{"[F] fatal error", "fatal"},
		{"[T] trace message", "trace"},
		{"[V] verbose message", "trace"},
		{"12:00:00 [I] starting up", "info"},
		// A generic type parameter or index is not a level tag.
		{"   at NzbDrone.Common.Http.HttpClient.GetAsync[T](HttpRequest request) in ./HttpClient.cs:line 333", "unknown"},
		{"value = items[I] + 1", "unknown"},
		// Issue #4768: a real level prefix must win over a level word in the message body.
		{"INFO: connection established, retrying after error: timeout", "info"},
		{"INFO handling request failed with error: bad gateway", "info"},
		{"2024-12-30T17:43:16Z INF some message about an error: foo", "info"},
		{"INFO request completed but contained ERROR token", "info"},
		{"WARN: connection error: retrying", "warn"},
		// Symmetric: an ERROR prefix still wins over a later info word.
		{"ERROR: handler failed, info: will retry", "error"},
		// .NET / Serilog / Microsoft.Extensions.Logging spell out "Information".
		{"Information: service started", "info"},
		{"[Information] service started", "info"},
		{"2024-12-30T17:43:16Z Information starting up", "info"},
		// VictoriaMetrics with -loggerTimezone
		{"2024-05-27T10:17:22.125+0200	info	VictoriaMetrics/lib/logger/flag.go:12	build version: vmbackup-20240425", "info"},
		{"2024-05-27T10:17:22.125+0200	error	VictoriaMetrics/lib/storage/storage.go:20	cannot open file", "error"},
		{"2024-05-27T10:17:22.125-0330	info	VictoriaMetrics/app/vmagent/main.go:12	retrying after error: timeout", "info"},
		{"2024-05-27T10:17:22+02:00 error cannot open file", "error"},
		{"2024-05-27T10:17:22+02:00 the info page has moved", "unknown"},
		{container.Fields[string]{
			{Key: "level", Value: "Information"},
		}, "info"},
		{container.Fields[any]{
			{Key: "@l", Value: "Information"},
		}, "info"},
		// Equal confidence between two different levels -> unknown (don't guess).
		{"saw info: here and error: there", "unknown"},
		{"[INFO] [DEBUG] both bracketed", "unknown"},
		{container.Fields[any]{
			{Key: "key", Value: "value"},
			{Key: "level", Value: "warning"},
		}, "warn"},
		// Monolog's line format (Laravel, Symfony).
		{"[2026-12-23T07:00:00.123456+00:00] app.DEBUG: Notified event \"kernel.request\" [] []", "debug"},
		{"[2026-12-23T07:00:00.123456+00:00] request.INFO: Matched route \"home\". {\"route\":\"home\"} []", "info"},
		{"[2026-12-23 07:00:00] local.NOTICE: Cache rebuilt", "info"},
		{"[2026-12-23 07:00:00] production.WARNING: Slow query", "warn"},
		{"[2026-12-23 07:00:00] production.ERROR: Undefined variable $order", "error"},
		{"[2026-12-23 07:00:00] production.CRITICAL: Payment gateway unreachable", "fatal"},
		{"[2026-12-23 07:00:00] production.ALERT: Disk almost full", "fatal"},
		{"[2026-12-23 07:00:00] production.EMERGENCY: Database is down", "fatal"},
		{"production.ERROR: Undefined variable $order", "error"},
		{"[2026-12-23 07:00:00] production.INFO: retrying after error: timeout", "info"},
		{"[2026-12-23 07:00:00] see config.ERROR: section", "unknown"},
		{"An alert.ALERT was raised", "unknown"},
		// Fail2ban native format (issue #5334).
		{"2026-10-04 08:30:00,124 fail2ban.server         [1]: INFO    Starting Fail2ban v1.1.0", "info"},
		{"2026-10-04 08:31:02,111 fail2ban.filters        [1]: NOTICE  [sshd] Ready to monitor log file /var/log/auth.log", "info"},
		{"2026-10-04 08:32:15,004 fail2ban.filter         [1]: DEBUG   [sshd] Processing line: Oct  4 08:32:14 server sshd[1234]: Failed password for invalid user admin from 192.168.1.150 port 54321 ssh2", "debug"},
		{"2026-10-04 08:32:15,005 fail2ban.filter         [1]: TRACEDEBUG [sshd] Regex match found for <HOST> (192.168.1.150)", "trace"},
		{"2026-10-04 08:32:15,006 fail2ban.filter         [1]: HEAVYDEBUG [sshd] Current failures for 192.168.1.150: 1", "trace"},
		{"2026-10-04 08:35:40,299 fail2ban.filter         [1]: WARNING [sshd] 'ignoreregex' not defined in 'Definition'. Using default one: ''", "warn"},
		{"2026-10-04 08:40:12,842 fail2ban.filter         [1]: INFO    [sshd] Found 192.168.1.150 - 2026-10-04 08:40:12", "info"},
		{"2026-10-04 08:40:14,210 fail2ban.actions        [1]: NOTICE  [sshd] Ban 192.168.1.150", "info"},
		{"2026-10-04 08:40:14,350 fail2ban.action         [1]: ERROR   [sshd] Failed to execute ban action 'iptables-multiport' for 192.168.1.150: command returned 1", "error"},
		{"2026-10-04 08:45:00,001 fail2ban.database       [1]: CRITICAL Database connection lost unexpectedly. Attempting emergency SQLite recovery.", "fatal"},
		{"2026-10-04 08:30:00,124 fail2ban.server         [1]: INFO    retrying after error: timeout", "info"},
		{"fail2ban.server         [1]: INFO    Starting Fail2ban v1.1.0", "info"},
		{"fail2ban                [1]: INFO    Using socket file /var/run/fail2ban/fail2ban.sock", "info"},
		{"fail2ban.actions        [1]: NOTICE  Ban 192.168.1.150", "info"},
		// NestJS (Immich): the upper-case level wins over "error:" in the message.
		{"[Nest] 7  - 10/12/2026, 10:00:00 AM     LOG [Api:EventRepository] Websocket Connect: abc", "info"},
		{"[Nest] 7  - 10/12/2026, 10:00:00 AM    WARN [Microservices:StorageService] Error: EROFS: read-only file system, unlink '/x'", "warn"},
		{"[Nest] 25  - 10/11/2026, 10:30:32 PM   DEBUG [Api:Bootstrap] Socket error: read ECONNRESET", "debug"},
		{"[Nest] 7  - 10/12/2026, 10:00:00 AM   ERROR [Microservices:JobService] Unable to run job handler", "error"},
		{"[Nest] 7  - 10/12/2026, 10:00:00 AM VERBOSE [Api:LoggingInterceptor] GET /api/server/ping 200", "trace"},
		{"[Nest] 7  - 10/12/2026, 10:00:00 AM     LOG [Microservices:MetadataService] Error reading exif, falling back", "info"},
		// Loguru
		{"2026-12-30 19:54:28.960 +00:00 | SUCCESS  | __main__:<module>:4 - Backup finished", "info"},
		{"\x1b[32m2026-12-30 19:54:29.060 +00:00\x1b[0m | \x1b[32m\x1b[1mSUCCESS \x1b[0m | \x1b[36m__main__\x1b[0m - \x1b[32m\x1b[1mRetried after error: timeout\x1b[0m", "info"},
		{"2026-12-30 19:54:28.959 +00:00 | ERROR    | __main__:<module>:4 - got SUCCESS from the wrong host", "error"},
		{"2026-12-30 19:54:28.960 | SUCCESS  | app:run:4 - Retried after error: timeout", "info"},
		{"2026-12-30 19:54:28 Payment SUCCESS but error: webhook failed", "error"},
		{"  status: SUCCESS", "unknown"},
		{"| SUCCESS | 3s |", "info"},
		// Postgres default prefix. DETAIL/STATEMENT are not levels.
		{"2026-10-08 19:37:00.681 UTC [61] LOG:  database system is ready to accept connections", "info"},
		{"2026-10-08 19:37:00.681 UTC [61] LOG:  could not receive data from client: Connection reset by peer", "info"},
		{"2026-10-08 19:37:00.681 UTC [61] WARNING:  there is no transaction in progress", "warn"},
		{"2026-10-08 19:37:00.681 UTC [61] ERROR:  relation \"x\" does not exist", "error"},
		{"2026-10-05 01:35:24.746 EDT [148304] FATAL:  connection to client lost", "fatal"},
		{"2026-10-08 19:37:00.681 UTC [61] PANIC:  could not write to file \"pg_wal/xlogtemp.1\": No space left on device", "fatal"},
		{"2026-10-08 19:37:00.681 +03 [61] LOG:  checkpoint starting: time", "info"},
		{"2026-10-08 19:37:00.681 UTC [61] STATEMENT:  select * from users", "unknown"},
		{"LOG:  database system is ready to accept connections", "info"},
		{"PANIC:  could not locate a valid checkpoint record", "fatal"},
		{"Login failed for user", "unknown"},
		// Winston with a label: the level comes before the message, so a later
		// upper-case word does not override it.
		{"[api] info: upstream returned ERROR 502", "info"},
		{"[worker] warn: retrying, FAIL count=2", "warn"},
		// Lower-case panic is not a level: the line's own error wins.
		{"panic: runtime error: index out of range [3] with length 3", "error"},
		{"http: recovered from panic: runtime error: invalid memory address", "error"},
		// What Go, Python, Java and Rust print when an error is not caught.
		{"panic: boom", "error"},
		{"panic: assignment to entry in nil map", "error"},
		{"Traceback (most recent call last):", "error"},
		{"2026-12-23 07:00:00 Traceback (most recent call last):", "error"},
		{"Exception in thread Thread-1 (<lambda>):", "error"},
		{"Exception in thread \"main\" java.lang.RuntimeException: start failed", "error"},
		{"thread 'main' (55204075) panicked at m.rs:1:156:", "error"},
		{"thread '<unnamed>' panicked at src/main.rs:2:5:", "error"},
		{"thread 'main' has panicked before", "unknown"},
		{"INFO recovered, see Traceback (most recent call last):", "info"},
		{"Don't panic: it is only a drill", "unknown"},
		// zap's console encoder, at DPanic.
		{"2026-12-23T07:00:00.000Z\tDPANIC\tmain.go:12\tboom", "fatal"},
		// MariaDB notes.
		{"2026-10-12 10:00:00 0 [Note] mariadbd: ready for connections.", "info"},
		// MySQL 8 writes startup and shutdown at its own level. [System] can name a component too.
		{"2026-12-28T10:00:02.123456Z 0 [System] [MY-010931] [Server] /usr/sbin/mysqld: ready for connections. Version: '8.4.7'  socket: '/var/run/mysqld/mysqld.sock'  port: 3306  MySQL Community Server - GPL.", "info"},
		{"[ERROR] [System] disk is full", "error"},
		{"The system is ready", "unknown"},
		// nginx: emerg and alert are its two worst levels.
		{"nginx: [emerg] host not found in upstream \"app\" in /etc/nginx/conf.d/default.conf:3", "fatal"},
		{"2026/12/23 06:00:00 [emerg] 1#1: bind() to 0.0.0.0:80 failed (98: Address already in use)", "fatal"},
		{"2026/12/23 06:00:00 [alert] 1#1: worker process 7 exited on signal 11", "fatal"},
		{"2026/12/23 06:00:00 [crit] 7#7: *1 connect() to unix:/run/app.sock failed", "fatal"},
		{"[EMERGENCY] shutting down", "fatal"},
		{container.Fields[string]{
			{Key: "level", Value: "emerg"},
		}, "fatal"},
		{container.Fields[any]{
			{Key: "severity", Value: "ALERT"},
		}, "fatal"},
		{container.Fields[any]{
			{Key: "severity", Value: "EMERGENCY"},
		}, "fatal"},
		// "alert" and "emergency" are everyday words, and [alert] can be a component.
		{"[INFO] [alert] rule evaluated", "info"},
		{"12:00:00 INFO [alert] rule evaluated", "info"},
		{"Alert: disk usage is back to normal", "unknown"},
		{"sending alert: disk usage", "unknown"},
		{"Emergency contact updated", "unknown"},
		// The level in the header wins over a level word in the message, whatever
		// the header looks like.
		{"2026-12-25 00:30:00.123 | DEBUG    | app.main:run:42 - retrying after error: timeout", "debug"},
		{"2026-12-25 00:30:00.1234|INFO|App.Program|retrying after error: timeout", "info"},
		{"2026-12-25 00:30:00.1234|Error|App.Program|shutting down", "error"},
		{"[2026-12-25 00:30:00,123: WARNING/MainProcess] retrying after error: timeout", "warn"},
		{"[2026-12-25T00:30:00Z INFO  app::server] retrying after error: timeout", "info"},
		{"[1766622600] unbound[1:0] info: retrying after error: timeout", "info"},
		{"Dec 25 00:30:00 imap(user)<7><abc>: Info: retrying after error: timeout", "info"},
		{"2016-09-28 04:30:31, Info                  CBS    Warning: Unrecognized attribute.", "info"},
		{"[ERROR|main|L42] 2026-12-25T00:30:00+0000: retrying", "error"},
		// structlog pads the level inside its bracket.
		{"2026-12-25T00:30:00.123456Z [info     ] request finished", "info"},
		{"2026-12-25T00:30:00.123456Z [error    ] request failed", "error"},
		{"[Api.Worker] [00:30:00 DBG] tick", "debug"},
		// Logback's own status lines.
		{"00:30:00,123 |-INFO in ch.qos.logback.classic.jul.LevelChangePropagator - Propagating ERROR level", "info"},
		{"2026-12-25 00:30:00 (main)INFO - retrying after error: timeout", "info"},
		// Level words that are part of something else.
		{"    self._log(ERROR, msg, args, **kwargs)", "unknown"},
		{"2026-12-25 00:30:00.123 UTC [61] STATEMENT:  EXPLAIN (VERBOSE, ANALYZE) select 1", "unknown"},
		{"\u2139 fail 0", "unknown"},
		{"    log(x, ERROR, msg)", "unknown"},
		{"2026-12-25 00:30:00.123 UTC [61] STATEMENT:  EXPLAIN (ANALYZE, VERBOSE) select 1", "unknown"},
		{"3 ALERT rules loaded", "unknown"},
		// Upper case at the end of a sentence is what it talks about.
		{"log level set to ERROR", "unknown"},
		{"2026-12-25 07:00:00 app started with level INFO", "unknown"},
		{"12 passed 0 FAIL", "unknown"},
		{"healthcheck status: FAIL", "error"},
		{"set the level (ERROR/WARN) first", "unknown"},
		{"job returned status (ERROR)", "unknown"},
		{"retry --ERROR x", "unknown"},
		{"web:12: (ERROR/3) retrying", "error"},
		// logfmt that ParseLogFmt refuses: Argo Workflows writes a key with a space.
		{`time="2025-05-06T23:24:23.569Z" level=info msg="Workflow to be dehydrated" Workflow Size=1119`, "info"},
		{`time="2025-05-06T23:24:23.569Z" level=error msg="error: x" Workflow Size=1119`, "error"},
		{`time="2025-05-06T23:24:23.569Z" level=info msg="failed with error: x" Workflow Size=1119`, "info"},
		{`2025-11-14T07:01:11.063364452Z level=error msg="Error running exec 2bdbf255470b5a38 in container"`, "error"},
		{`[safeline-tengine] level=ERROR msg="exec cmd failed" error="signal: killed" module=client`, "error"},
		{`grafana_1   | t=2019-04-16T08:08:32+0000 lvl=eror msg="Server shutdown" logger=server`, "error"},
		{"INFO[0000] started level=error msg=x", "info"},
		{"set level=debug to see more", "unknown"},
		{"Server started level=error port=8080", "unknown"},
		{"Starting worker with level=error concurrency=4", "unknown"},
		{"The only setting I set is --log.level=INFO", "unknown"},
		{"run with --loglevel=error --port=80", "unknown"},
		// One line for each rule of the scanner that no real format above needs.
		{"[ E ] retrying", "unknown"},
		// npm up to v9 and node-gyp write their level as "ERR!".
		{"npm ERR! code ELIFECYCLE", "error"},
		{"npm ERR! app@1.0.0 start: `node index.js`", "error"},
		{"\x1b[37;40mnpm\x1b[0m \x1b[0m\x1b[31;40mERR!\x1b[0m \x1b[0m\x1b[35merrno\x1b[0m 1", "error"},
		{"gyp ERR! build error", "error"},
		{"npm WARN deprecated x@1", "warn"},
		// npm 10 and later write it in lower case, with a bare "npm error" between paragraphs.
		{`npm error Missing script: "nope"`, "error"},
		{"npm error", "error"},
		{"npm error   npm run", "error"},
		{"npm warn deprecated x@1", "warn"},
		{"npm info using npm@11.16.0", "info"},
		{"npm verbose title npm start", "trace"},
		{"the npm error is gone", "unknown"},
		{"npm run error", "unknown"},
		{"STDERR! nothing to see", "unknown"},
		{"the worker got ERR! from upstream", "unknown"},
		{"PANIC! at the disk", "unknown"},
		// Telegraf.
		{"2022-02-26T23:03:30Z E! [inputs.ping] Error in plugin: host 2001:db8::1: ping6: illegal option -- x", "error"},
		{"2025-12-27T10:37:45Z W! Outputs are not used in testing mode!", "warn"},
		{"2025-12-27T10:37:45Z I! Loading config: /etc/telegraf/telegraf.conf", "info"},
		{"2025-12-27T10:37:45Z I! [agent] retrying, last error: timeout", "info"},
		{"2025-12-27T10:37:45+02:00 D! [agent] Initializing plugins", "debug"},
		{"E! Online", "unknown"},
		{"2025-12-27T10:37:45Z I am here", "unknown"},
		{"2025-12-27 plan E! is next", "unknown"},
		{"PANIC\tdisk full", "fatal"},
		{"- LOG-1234 closed", "unknown"},
		{"[ERROR] debug", "error"},
		{"[app::ERROR] retrying", "error"},
		{"[core:alert] retrying", "unknown"},
		{"[07:00:00] [main/error]: retrying", "unknown"},
		{"[07:00:00] [Worker (2)/INFO]: retrying", "info"},
		{"[note: only in v2]", "unknown"},
		{`it is "error" now`, "unknown"},
		{"worker INFO: retrying after error: timeout", "info"},
		{"worker\tWARN\tretrying", "warn"},
		{"level:error, retrying", "error"},
		{"app:info\tretrying", "info"},
		{"it went from WARN to ERROR now", "unknown"},
		{"retrying. failed, stopped; WARN is not ERROR here", "unknown"},
		{"- 1766622600 2026 12 25 node_12 CPU RAS KERNEL INFO retrying after ERROR state", "info"},
		{"  <Debug>true</Debug>", "unknown"},
		{`<?xml version="1.0"?><Error><Code>NoSuchKey</Code></Error>`, "unknown"},
		{"job (try 2 [ERROR] timeout) done", "error"},
		{"<-- [error] x -->", "error"},
		{"[[ERROR]] x", "error"},
		{"parse error: unexpected INFO token", "error"},
		{"[AUDIT LOG] 2026-12-25 00:30:00.123 [W] disk almost full", "warn"},
		{"2026-12-25 07:00:00 FTL started", "unknown"},
		// A Rust module path is not a level, the bracket after it is.
		{"[2026-12-25 00:30:00.123][app::error][DEBUG] tick", "debug"},
		{"[2026-12-25][00:30:00][tower_http::trace::on_failure][ERROR] response failed", "error"},
		{"[core:error] [pid 7] AH00094: retrying", "error"},
		{"[core:error] [INFO] retrying", "info"},
		{"[09:58:00 INF] [Error] is a component", "info"},
		// A progress line is cleared with a carriage return.
		{"[1/4] pulling\r[4/4] pulling\r\x1b[2KERROR: pull failed", "error"},
		{"\r\x1b[KERROR: could not find a version", "error"},
		{"2026-12-25T00:30:00Z E0806 14:55:55.980915       1 fsHandler.go:121] failed", "error"},
		{"app:ERROR|retrying", "error"},
		{"Thu Dec 25 07:00:00 CET 2026 worker WARN retrying, error: timeout", "warn"},
		{"Stack trace:", "unknown"},
		{"    err := retry()", "unknown"},
		{"error_count 3", "unknown"},
		{"error.log rotated", "unknown"},
		{"the default changed (note: only in v2)", "unknown"},
		{"it is slower \u2014 note that it retries", "unknown"},
		// Negative tests: ordinary prose containing level words or 'fail' prefix.
		{"ordinary prose containing notice", "unknown"},
		{"ordinary prose containing critical", "unknown"},
		{"ordinary prose containing note", "unknown"},
		{"ordinary prose containing panic", "unknown"},
		{"failed to write log: disk full", "unknown"},
		{"ordinary prose containing fail", "unknown"},
		{"msg: error handling enabled", "unknown"},
		{"config loaded: critical=false", "unknown"},
		{"user: info requested", "unknown"},
		{nilOrderedMap, "unknown"},
		{nil, "unknown"},
	}

	for _, test := range tests {
		name, _ := json.Marshal(test.input)
		t.Run(string(name), func(t *testing.T) {
			actual := guessLogLevel(&container.LogEvent{Message: test.input})
			if actual != test.expected {
				t.Errorf("Expected %s, got %s", test.expected, actual)
			}
			if line, ok := test.input.(string); ok {
				assertErrorLineAgrees(t, ts+line)
			}
		})
	}
}

func TestCutTimestamp(t *testing.T) {
	for _, test := range []struct{ input, expected string }{
		{"2024-05-27T10:17:22.125+0200\tinfo", "info"},
		{"2024-05-27 10:17:22,125-07:00 info", "info"},
		{"2024/05/27 10:17:22Z info", "info"},
		{"2024-05-27 10:17AM info", "info"},
		{"2024-05-27 10:17:22 +00:00 | INFO", "+00:00 | INFO"},
		{"2024-05-27  info", "info"},
		{"2024-05-27 10:17:22] info", "10:17:22] info"},
		{"2024-05-27T10:17:22", "2024-05-27T10:17:22"},
		{"2024-05-27", "2024-05-27"},
		{"2024-05 info", "2024-05 info"},
		{"", ""},
	} {
		if actual := cutTimestamp(test.input); actual != test.expected {
			t.Errorf("cutTimestamp(%q) = %q, want %q", test.input, actual, test.expected)
		}
	}
}

// A line can be a megabyte long, so the scan must not look for the end of the
// line again at every bracket.
func TestGuessLongLine(t *testing.T) {
	start := time.Now()
	guessFromString(strings.Repeat("[", container.MaxLogLineBytes))
	if took := time.Since(start); took > time.Second {
		t.Errorf("took %s", took)
	}
}

// Level-less lines are the slow case: the guesser reads them to the end.
func BenchmarkGuessLogLevel(b *testing.B) {
	for _, bench := range []struct{ name, message string }{
		{"prefix", "INFO request handled path=/v1/orders/123456 status=200 duration=12ms"},
		{"midline", "2026-12-23 07:00:00.000  INFO 1 --- [main] c.e.App : Started App in 3 seconds"},
		{"levelless", `10.0.0.1 - - [23/Dec/2026:07:00:00 +0000] "GET /index.html HTTP/1.1" 200 1234 "-" "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko)"`},
		{"json", `{"level":"info","msg":"request handled","path":"/v1/orders","status":200}`},
	} {
		event := createEvent(ts+bench.message, container.STDOUT)
		b.Run(bench.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				guessLogLevel(event)
			}
		})
	}
}
