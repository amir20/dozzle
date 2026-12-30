import type { RouteLocationRaw } from "vue-router";

/**
 * What slice of a container's log a view shows. A range with no end stays live:
 * "the last 15 minutes" keeps following, so it is the live route with a start,
 * and only a range that ends at a fixed time freezes into the historical view.
 */
export type TimeRange =
  // `at` opens it on a moment in the past, from where it reads on to now.
  | { kind: "live"; at?: Date }
  | { kind: "since"; since: Date; relative?: RelativeSpan }
  | { kind: "range"; from: Date; until: Date };

/** The moment in the past a live view was opened on. */
export const momentOf = (range: TimeRange) => (range.kind === "live" ? range.at : undefined);

export const RELATIVE_SPANS = {
  "15m": 15 * 60_000,
  "1h": 60 * 60_000,
  "6h": 6 * 60 * 60_000,
  "24h": 24 * 60 * 60_000,
} as const;

export type RelativeSpan = keyof typeof RELATIVE_SPANS;

// hasOwn, not `in`: the value comes from the URL, and inherited keys like
// "constructor" would otherwise pass and resolve to an Invalid Date.
const isRelative = (value: string): value is RelativeSpan => Object.hasOwn(RELATIVE_SPANS, value);

const validDate = (value: unknown) => {
  if (typeof value !== "string" || value === "") return undefined;
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? undefined : date;
};

/**
 * `?since=` on the live route: a relative span (`15m`), resolved against now
 * when the view opens so a bookmark keeps meaning "the last 15 minutes", or an
 * absolute time.
 */
export function parseSince(value: unknown, now = Date.now()): TimeRange {
  if (typeof value === "string" && isRelative(value)) {
    return { kind: "since", since: new Date(now - RELATIVE_SPANS[value]), relative: value };
  }
  const since = validDate(value);
  return since ? { kind: "since", since } : { kind: "live" };
}

/** `?at=` on an app's page: the moment it opens on. */
export function parseAt(value: unknown): TimeRange | undefined {
  const at = validDate(value);
  return at && { kind: "live", at };
}

/** `/container/:id/time/:datetime?until=`; without `until` it is a single moment, which opens on the app's page. */
export function parseRange(datetime: string, until: unknown): TimeRange | undefined {
  const from = validDate(datetime);
  const end = validDate(until);
  return from && end && end > from ? { kind: "range", from, until: end } : undefined;
}

export function timeRangeRoute(containerId: string, range: TimeRange): RouteLocationRaw {
  switch (range.kind) {
    case "live":
      return { name: "/container/[id]", params: { id: containerId } };
    case "since":
      return {
        name: "/container/[id]",
        params: { id: containerId },
        query: { since: range.relative ?? range.since.toISOString() },
      };
    case "range":
      return {
        name: "/container/[id].time.[datetime]",
        params: { id: containerId, datetime: range.from.toISOString() },
        query: { until: range.until.toISOString() },
      };
  }
}

/** `from`/`to` for a request that should hold what the view holds (download, copy). */
export function appendRangeParams(params: URLSearchParams, range: TimeRange) {
  if (range.kind === "range") {
    params.append("from", range.from.toISOString());
    params.append("to", range.until.toISOString());
  } else if (range.kind === "since") {
    params.append("from", range.since.toISOString());
  }
}

/**
 * A range of `span` centered on a moment, for jumping to lines an empty view
 * points at. Never ends in the future.
 */
export function rangeAround(at: Date, span: number, now = Date.now()): TimeRange {
  const until = Math.min(now, at.getTime() + span / 2);
  return { kind: "range", from: new Date(until - span), until: new Date(until) };
}

/**
 * A time of day as a person types it: `9`, `9:05`, `09:05:30`, `9:05 pm`.
 * Returns hours, minutes and seconds on a 24-hour clock.
 */
export function parseTime(text: string): { h: number; m: number; s: number } | undefined {
  const match = text.trim().match(/^(\d{1,2})(?::(\d{2}))?(?::(\d{2}))?\s*([ap]\.?m\.?)?$/i);
  if (!match) return undefined;
  let h = Number(match[1]);
  const m = Number(match[2] ?? 0);
  const s = Number(match[3] ?? 0);
  const meridiem = match[4]?.[0].toLowerCase();
  if (meridiem) {
    if (h < 1 || h > 12) return undefined;
    h = (h % 12) + (meridiem === "p" ? 12 : 0);
  }
  if (h > 23 || m > 59 || s > 59) return undefined;
  return { h, m, s };
}

const pad = (n: number) => String(n).padStart(2, "0");

/** `15:04:05`, the form the time fields show and parseTime reads back. */
export function formatTime(d: Date): string {
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

const sameDay = (a: Date, b: Date) => a.toDateString() === b.toDateString();

/** A range compactly: times alone when it is today, the day too otherwise. */
export function formatRange(from: Date, until: Date, now = new Date()): string {
  const time = (d: Date) => d.toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" });
  const day = (d: Date) => d.toLocaleDateString(undefined, { month: "short", day: "numeric" });
  if (sameDay(from, until)) {
    return sameDay(from, now) ? `${time(from)} – ${time(until)}` : `${day(from)}, ${time(from)} – ${time(until)}`;
  }
  return `${day(from)} ${time(from)} – ${day(until)} ${time(until)}`;
}
