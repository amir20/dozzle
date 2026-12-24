---
name: log-parsing
description: Use when changing how Dozzle parses log lines in internal/container/logparse, such as a log level that is missing or wrong, a new logger's format, a JSON or logfmt level key, a duplicated timestamp prefix, or multi-line grouping
---

# Log Parsing

Every log line of every container goes through `internal/container/logparse`. A matcher
that is slightly too loose mislabels lines for everyone, so the bar is: fix the format
you have a real line for, and change nothing else.

## Where things live

| File                  | Owns                                                                                                            |
| --------------------- | --------------------------------------------------------------------------------------------------------------- |
| `event_generator.go`  | The pipeline: read a line, `createEvent` (JSON, then prefixed JSON, then logfmt, then plain text), guess, group |
| `level_guesser.go`    | Level words (`logLevels`) and the scanner for **plain text** lines                                              |
| `level_fields.go`     | Levels in **JSON and logfmt**: `levelKeys`, numeric levels, OpenTelemetry, MongoDB                              |
| `error_line.go`       | `mayBeError`, a fast filter in front of the guesser for the histogram's error count                             |
| `prefixed_json.go`    | Text followed by a JSON object (zap's console encoder)                                                          |
| `logfmt.go`           | `key=value` lines                                                                                               |
| `timestamp_prefix.go` | Timestamps in the text that repeat Docker's                                                                     |

## Procedure

1. **Get a real line.** Copy it from `docker logs` or the logger's source or docs, with
   its exact spacing. Don't write one from memory. Know how the format spells its other
   levels too.

2. **Add test cases first**, and see them fail. Plain text goes in `TestGuessLogLevel`,
   JSON and logfmt keys in `TestGuessLevelKeys`. Both also check that `IsErrorLine`
   agrees. Add:
   - the line at info, and at error or fatal
   - the line at info with `error:` in its message: it must stay info
   - a near miss: ordinary text that looks similar and must stay `unknown`

   ```bash
   go test ./internal/container/logparse -run 'TestGuess'
   ```

3. **Make the smallest change that passes.** Take the first that fits:
   1. A new spelling of a level: add it to `logLevels`. It then matches everywhere, in any
      case, so it must not be an everyday word. One that is goes in `upperOnlyLevels`
      ("LOG") or `taggedOnlyLevels` ("alert").
   2. A new JSON or logfmt key: add it to the end of `levelKeys`. The order is the priority.
      Add it to `LEVEL_KEYS` in `assets/utils/readable.ts` too.
   3. A new line shape: check first that it isn't read already. `guessFromString` takes the
      first level word in the header (timestamps, brackets, thread and logger names), so
      most formats need no code. If one does, add a case to `levelWord.read` with a sample
      line in its comment, and require the punctuation that makes the format unmistakable.

   `read` runs on every level word of every line, so a case that accepts lower-case words
   without punctuation around them will match prose.

4. **An error or fatal word also goes in `mayBeError`.** It may let through too much, never
   too little: a word it doesn't know is missing from the histogram.
   `TestMayBeErrorKnowsEveryAlias` covers the words. For a new key or number that means an
   error, add a line to `errorLineCorpus`.

5. **Run everything, and compare the benchmark** with `main` if you touched a matcher or
   `createEvent`:

   ```bash
   go test -race ./internal/container/...
   go test ./internal/container/logparse -run xxx -bench . -count 5
   ```

   `levelless` scans the whole line, so it shows the cost of a change.

6. Run the `verify` skill before opening the PR.

## Rules

- **Never use severity to break a tie.** The first level in the header wins. Without
  one, two different levels written the same way in the message mean `unknown`.
- **Don't change an existing expected value to make a test pass.** Each one is a format
  somebody reported. If it has to change, say so in the PR.
- **`unknown` is a fine answer.** A missing level is a small annoyance, a wrong one sets
  off alerts and hides lines behind the level filter.
- **A new canonical level** (the first word of a group) is a UI change too: `Level` in
  `assets/models/LogEntry.ts`, its color and its filter. Map to an existing one instead.
- **Bound anything that buffers.** Containers write endless lines without newlines or
  levels, see `maxGroupLines` and `container.MaxLogLineBytes`.
- **Every send in `event_generator.go` selects on `ctx.Done()`**, and every goroutine ends
  when the reader ends or the context is cancelled.
- One format per PR, titled `fix(logs): read the level of <app> log lines`.
- Not wanted: a filter in front of `guessFromString`, or settings for custom level patterns.
