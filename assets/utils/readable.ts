// Reads a structured line the way a person scans it: what it says, then if it
// was a request, how it went. Used by the "Readable" line style; "Raw" keeps the
// line's own field order and never calls this.
//
// The same keys Dozzle Cloud reads (ui/app/utils/log-reading.ts there), so a
// line reads the same in both.

const MESSAGE_KEYS = ["msg", "message", "event", "event.action"];
const METHOD_KEYS = ["method", "http.method", "http.request.method"];
const PATH_KEYS = ["path", "url.path", "http.target", "url"];
const STATUS_KEYS = ["status", "http.status", "http.response.status_code", "statusCode"];
const ERROR_KEYS = ["error", "err", "error.message", "exception", "exc_info", "reason"];
// Each unit's keys, and what one of it is in milliseconds.
const DURATION_KEYS: Array<[string[], number]> = [
  [["event.duration", "duration_ns", "latency_ns", "durationNanos"], 1e-6],
  [["duration_us", "latency_us", "duration_micros"], 1e-3],
  [["duration_ms", "latency_ms", "responseTime", "response_time_ms", "took_ms", "took", "elapsed_ms"], 1],
  [["duration_s", "latency_s", "request_time", "elapsed"], 1000],
  [["duration", "latency"], 1],
];

/** A row standing for lines in a row that said the same thing. */
export interface FoldRun {
  id: number;
  size: number;
  open: boolean;
}

/** Fields that repeat what the row already shows: its timestamp and its level marker. */
export const TIME_KEYS = ["time", "ts", "timestamp", "@timestamp", "t"];
export const LEVEL_KEYS = [
  "level",
  "lvl",
  "severity",
  "log.level",
  "@l",
  "severityText",
  "severityNumber",
  "levelname",
  "Level",
  "LogLevel",
  "log_level",
  "loglevel",
  "@level",
  "logLevel",
];

export interface Reading {
  title?: string;
  method?: string;
  path?: string;
  status?: number;
  durationMs?: number;
  error?: string;
  /**
   * The message only restates the request ("POST /api/events ⇒ HTTP 400"), so
   * the headline shows the request once instead of twice.
   */
  titleRepeatsRequest?: boolean;
  /** The keys read into the parts above, so they aren't repeated among the fields. */
  used: Set<string>;
}

/**
 * Caddy's access and error logs, whose `duration` is in seconds. A search match
 * in the logger's name arrives wrapped in <mark>.
 */
const isCaddy = ({ logger }: Record<string, unknown>) =>
  typeof logger === "string" && /^http\.log\.(access|error)\b/.test(logger.replace(/<\/?mark>/g, ""));

/** `line` is the whole line, for when `fields` leaves out the ones the user hid. */
export function readFields(fields: Record<string, unknown>, line = fields): Reading {
  const used = new Set<string>();
  const str = (keys: string[]) => {
    for (const k of keys) {
      const v = fields[k];
      if (typeof v === "string" && v !== "") {
        used.add(k);
        return v;
      }
    }
    return undefined;
  };
  const num = (keys: string[]) => {
    for (const k of keys) {
      const v = fields[k];
      const numeric =
        typeof v === "number" || v instanceof Number || (typeof v === "string" && /^\d+(\.\d+)?$/.test(v));
      const n = numeric ? Number(v) : NaN;
      if (Number.isFinite(n)) return { k, n };
    }
    return undefined;
  };

  const r: Reading = { used };
  r.title = str(MESSAGE_KEYS);
  r.error = str(ERROR_KEYS);

  // Method and status make it a request. Path and duration only join the title
  // then: on any other line they are ordinary fields and stay where they were.
  const method = str(METHOD_KEYS);
  const status = num(STATUS_KEYS);
  if (method !== undefined || status !== undefined) {
    r.method = method;
    if (status) {
      r.status = status.n;
      used.add(status.k);
    }
    r.path = str(PATH_KEYS);
    for (const [keys, factor] of DURATION_KEYS) {
      const d = num(keys);
      if (d) {
        r.durationMs = d.n * (d.k === "duration" && isCaddy(line) ? 1000 : factor);
        used.add(d.k);
        break;
      }
    }
    r.titleRepeatsRequest = r.title !== undefined && restatesRequest(r.title, r);
  }
  return r;
}

/**
 * Whether a message says nothing the request headline doesn't: with its method,
 * path, status, "HTTP", a duration and punctuation taken out, nothing is left.
 * "POST /api/events ⇒ HTTP 400 (472ms)" restates; "rate limited on /api/orders"
 * does not, and is shown.
 */
function restatesRequest(title: string, r: Reading): boolean {
  if (r.method === undefined && r.path === undefined) return false;
  let rest = title;
  for (const part of [r.method, r.path]) {
    if (part) rest = rest.split(part).join(" ");
  }
  rest = rest.replace(/\bHTTP(\/[\d.]+)?\b/gi, " ");
  // Only when the headline shows a duration; otherwise "35ms" in the message is
  // the one place the line says how long it took.
  if (r.durationMs !== undefined) rest = rest.replace(/\d+(\.\d+)?\s*(ns|µs|us|ms|s)\b/gi, " ");
  // Remove the status last so a 200 doesn't leave "ms" behind in "200ms".
  if (r.status !== undefined) rest = rest.split(r.status.toString()).join(" ");
  rest = rest.replace(/[^\p{L}\p{N}]+/gu, " ");
  return rest.trim() === "";
}

export function formatDuration(ms: number): string {
  if (ms >= 1000) return `${(ms / 1000).toFixed(1)}s`;
  if (ms >= 10) return `${Math.round(ms)}ms`;
  return `${ms.toFixed(1)}ms`;
}

/**
 * What a line says, for folding repeats: lines in a row with the same key fold
 * into one. A structured line's message, error and status, so a 500 never
 * hides behind a run of 200s that log the same message.
 */
export function repeatKey(fields: Record<string, unknown>): string | undefined {
  const r = readFields(fields);
  if (r.title === undefined && r.error === undefined) return undefined;
  return `${r.title ?? ""}\u0000${r.error ?? ""}\u0000${r.status ?? ""}`;
}
