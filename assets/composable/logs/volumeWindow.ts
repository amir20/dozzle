import type { LogHistogram } from "./logHistogram";

// The least the strip covers, so an app started a minute ago is not a strip of seconds.
const SHORTEST = 2 * 60_000;

/** Where the strip starts: at the oldest line, once that is known. */
export const stripStart = (oldest: number, now: number) => Math.min(oldest, now - SHORTEST);

/**
 * The counts from the first line on. Before it there is nothing to show: Docker threw the
 * older lines away, or there are more than the server counts.
 */
export function fromFirstLine(h: LogHistogram): LogHistogram {
  const known = h.scannedFrom?.getTime() ?? 0;
  const counted = h.total.findIndex((n, i) => n > 0 && h.start.getTime() + (i + 1) * h.width > known);
  // A count that stopped short within the last bar leaves none known: its lines are still where to look closer.
  const first = counted < 0 ? h.total.findIndex((n) => n > 0) : counted;
  if (first <= 0) return h;
  return {
    ...h,
    start: new Date(h.start.getTime() + first * h.width),
    total: h.total.slice(first),
    errors: h.errors.slice(first),
  };
}

/** Whether the lines fill so little of the time counted that it is worth counting again from their start. */
export const fillsTooLittle = (lines: LogHistogram, counted: LogHistogram) =>
  counted.total.length * counted.width > SHORTEST * 1.5 && lines.total.length < counted.total.length / 3;

// The last bar ends where the counts do, not where it would be full.
const endOf = (h: LogHistogram, now: Date) => Math.min(h.start.getTime() + h.total.length * h.width, now.getTime());

/** How much of the log, in lines, comes before a moment: 0 at its first line, 1 at the newest. */
export function shareBefore(h: LogHistogram, now: Date, at: Date): number {
  const all = h.total.reduce((sum, n) => sum + n, 0);
  const end = endOf(h, now);
  if (all === 0 || at.getTime() >= end) return 1;
  let before = 0;
  for (const [i, lines] of h.total.entries()) {
    const from = h.start.getTime() + i * h.width;
    const through = (at.getTime() - from) / (Math.min(from + h.width, end) - from);
    if (through < 1) return (before + lines * Math.max(0, through)) / all;
    before += lines;
  }
  return 1;
}

/** The bars with far more errors than the rest, by the time in the middle of each. An app that always logs some has none. */
export function errorBursts(h: LogHistogram): Date[] {
  const usual = h.errors.reduce((sum, n) => sum + n, 0) / h.errors.length;
  return h.errors.flatMap((n, i) => (n > usual * 3 ? [new Date(h.start.getTime() + (i + 0.5) * h.width)] : []));
}

/** The moment with that share of the lines before it. Never within a quiet stretch. */
export function timeAtShare(h: LogHistogram, now: Date, share: number): Date {
  let left = share * h.total.reduce((sum, n) => sum + n, 0);
  const end = endOf(h, now);
  for (const [i, lines] of h.total.entries()) {
    const from = h.start.getTime() + i * h.width;
    if (lines > 0 && left < lines) return new Date(from + (left / lines) * (Math.min(from + h.width, end) - from));
    left -= lines;
  }
  return new Date(end);
}
