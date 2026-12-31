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
