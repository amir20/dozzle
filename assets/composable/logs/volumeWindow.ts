import type { HistogramWindow } from "./logHistogram";

const HOUR = 60 * 60_000;

/**
 * The hour the volume strip covers: the last one, or the one around `moment`. With lines
 * on screen that `shown` does not hold, it moves to put them in the middle, and otherwise
 * stays put so it does not slide under every scroll.
 */
export function volumeWindow(
  now: Date,
  moment?: Date,
  reading?: { shown: HistogramWindow; visible?: HistogramWindow },
): HistogramWindow {
  const until = (end: number) => {
    const to = Math.min(end, now.getTime());
    return { from: new Date(to - HOUR), to: new Date(to) };
  };
  if (!reading) return until(moment ? moment.getTime() + HOUR / 2 : now.getTime());
  const { shown, visible } = reading;
  if (!visible) return shown;
  // Scrolled up a little, the last hour is still the one to follow.
  const latest = until(now.getTime());
  const holds = (w: HistogramWindow) => visible.from >= w.from && visible.to <= w.to;
  if (now.getTime() - shown.to.getTime() < 60_000 && holds(latest)) return latest;
  if (holds(shown)) return shown;
  return until((visible.from.getTime() + visible.to.getTime()) / 2 + HOUR / 2);
}
