import type { HistogramWindow, LogHistogram } from "./logHistogram";

const HOUR = 60 * 60_000;
const DAY = 24 * HOUR;
const LENGTHS = [HOUR, 6 * HOUR, DAY, 3 * DAY, 7 * DAY, 30 * DAY];

const lengthOf = (w: HistogramWindow) => w.to.getTime() - w.from.getTime();

/** What is being read: the lines on screen, the window drawn for them, and whether the view follows the log. */
export interface Reading {
  shown: HistogramWindow;
  visible?: HistogramWindow;
  live: boolean;
}

/**
 * The time the volume strip covers: an hour, or longer where so little is logged that the
 * lines on screen fill it. It ends now while following the log, and starts around `moment`
 * otherwise. It moves only when it no longer holds the lines on screen, so it does not
 * slide or change length under every scroll.
 */
export function volumeWindow(now: Date, moment?: Date, reading?: Reading): HistogramWindow {
  const until = (end: number, length: number) => {
    const to = Math.min(end, now.getTime());
    return { from: new Date(to - length), to: new Date(to) };
  };
  if (!reading?.visible) return until(moment ? moment.getTime() + HOUR / 2 : now.getTime(), HOUR);

  const { shown, visible, live } = reading;
  // Twice what is on screen, so the outline has room to move.
  const fit = LENGTHS.findIndex((length) => length >= lengthOf(visible) * 2);
  const best = fit < 0 ? LENGTHS.length - 1 : fit;
  // One step longer than needed is kept until the lines fit twice over: at the border it would go back and forth.
  const longer = lengthOf(shown) === LENGTHS[best + 1] && lengthOf(visible) * 4 > LENGTHS[best];
  const length = LENGTHS[longer ? best + 1 : best];
  const kept = lengthOf(shown) === length;
  const holds = (w: HistogramWindow) => visible.from >= w.from && visible.to <= w.to;

  const latest = until(now.getTime(), length);
  const age = now.getTime() - shown.to.getTime();
  // Scrolled up a little, the latest lines are still the ones to follow, a step at a time: 15 seconds of an hour.
  if (live || (age < length / 60 && holds(latest))) return kept && age < length / 240 ? shown : latest;
  if (kept && holds(shown)) return shown;
  return until((visible.from.getTime() + visible.to.getTime()) / 2 + length / 2, length);
}

// The least a clipped window covers, so an app updated a minute ago is not a strip of seconds.
const SHORTEST = 2 * 60_000;

/** The window without the time before `known`, where nobody can say what was logged. */
export function knownPart(w: HistogramWindow, known: number): HistogramWindow {
  const from = Math.min(known, w.to.getTime() - SHORTEST);
  return known < w.to.getTime() && from > w.from.getTime() ? { from: new Date(from), to: w.to } : w;
}

/** The counts with the lines of containers that are gone added, and known back to `known`. */
export function withStored(h: LogHistogram, lines: { at: number; error: boolean }[], known: number): LogHistogram {
  const total = [...h.total];
  const errors = [...h.errors];
  for (const { at, error } of lines) {
    const i = Math.floor((at - h.start.getTime()) / h.width);
    if (i < 0 || i >= total.length) continue;
    total[i]++;
    if (error) errors[i]++;
  }
  // Where the containers still here were not counted back that far, their count decides.
  return { ...h, total, errors, scannedFrom: new Date(Math.max(known, h.scannedFrom?.getTime() ?? 0)) };
}
