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
  counted.total.length * counted.width > SHORTEST * 1.5 && lines.total.length < counted.total.length / 4;

/** Fewer, wider bars: each one `factor` of the old, and on the same times however the counts moved on. */
export function widerBars(h: LogHistogram, factor: number): LogHistogram {
  if (factor <= 1) return h;
  const width = h.width * factor;
  const first = Math.floor(h.start.getTime() / width);
  const at = (i: number) => Math.floor((h.start.getTime() + i * h.width) / width) - first;
  const sums = (counts: number[]) => {
    const wide = Array<number>(at(counts.length - 1) + 1).fill(0);
    counts.forEach((n, i) => (wide[at(i)] += n));
    return wide;
  };
  return { ...h, start: new Date(first * width), width, total: sums(h.total), errors: sums(h.errors) };
}

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
export const DAY = 24 * HOUR;
const STEPS = [1, 2, 5, 10, 15, 30, 60, 120, 180, 360, 720].map((n) => n * MINUTE);

/**
 * The times to name under the bars, none closer than `gap` ms: round clock times, or from
 * days on the middle of each day.
 */
export function axisTimes(from: number, to: number, gap: number): { at: number; day: boolean }[] {
  const step = STEPS.find((step) => step >= gap);
  const midnight = new Date(from).setHours(0, 0, 0, 0);
  const times = [];
  if (step) {
    // From each midnight anew: a day the clocks change is an hour longer or shorter.
    for (const day = new Date(midnight); day.getTime() <= to;) {
      let at = day.getTime();
      day.setDate(day.getDate() + 1);
      do {
        if (at >= from && at <= to) times.push({ at, day: false });
        at += step;
      } while (day.getTime() - at >= step);
    }
    return times;
  }
  const day = new Date(midnight + DAY / 2);
  for (; day.getTime() <= to; day.setDate(day.getDate() + Math.ceil(gap / DAY)))
    if (day.getTime() >= from) times.push({ at: day.getTime(), day: true });
  return times;
}
