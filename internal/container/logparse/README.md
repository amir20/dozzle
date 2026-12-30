# logparse

Turns raw log lines from Docker and Kubernetes into log events: parses JSON and logfmt, reads the level, and groups lines that belong together, such as a stack trace.

| File                  | What it does                                                                 |
| --------------------- | ---------------------------------------------------------------------------- |
| `event_generator.go`  | Reads the lines, detects JSON and logfmt, groups lines                       |
| `level_guesser.go`    | Reads the level of a plain text line                                         |
| `level_fields.go`     | Reads the level of a JSON or logfmt line from its fields                     |
| `error_line.go`       | Counts errors: a quick check that rules most lines out before the full guess |
| `prefixed_json.go`    | Parses text followed by a JSON object, as console encoders write             |
| `logfmt.go`           | Parses logfmt                                                                |
| `timestamp_prefix.go` | Finds a timestamp at the start of the line that repeats Docker's own         |

## How the level of a text line is read

Every log line goes through `guessFromString`, so it reads the line once, from left to right.

1. Colors and a leading timestamp are cut off.
2. A few loggers write the level as a single letter or symbol (klog, Tornado, Redis, Telegraf). Their headers have a fixed layout and are checked first.
3. Otherwise the line is read word by word. `levelWord.read()` looks at each word and the characters around it, and says whether it is a level and how sure that is.
4. The first level in the header wins, whatever the message says: `[api] info: upstream returned ERROR 502` is info. Without one, a level further in counts, unless two different ones are written the same way.

A line without a level joins the group before it. A level that is missed can show a success message as part of an error, and a level that is wrong can split a stack trace.

## Adding a log format

Start with the first of these that fits:

1. The level is a new word: add it to `logLevels`. If it is also an everyday word, use `upperOnlyLevels`, `taggedOnlyLevels` or `fieldOnlyLevels`.
2. The word is known but its place is not: add a case to `levelWord.read()`, next to the closest existing one. Loguru's `| SUCCESS  |` is an example.
3. The level is a letter or symbol in a fixed header: describe the header with `cutShape`, where `0` is any digit, as in `cutShape(s, "00:00:00")`. `isTornado` is an example.
4. The level is a JSON or logfmt field: add it to `level_fields.go`.

Then:

- Add real lines from the logger to `TestGuessLogLevel`, and lines that look similar but should keep their level.
- A new way to write error or fatal must also pass `mayBeError` in `error_line.go`, or those lines are missing from the error count. `TestGuessLogLevel` checks this for its lines.
- Compare the speed before and after: `go test ./internal/container/logparse -run xxx -bench GuessLogLevel -benchmem`
