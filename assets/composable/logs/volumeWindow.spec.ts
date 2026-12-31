import { describe, expect, test } from "vitest";
import { volumeWindow } from "./volumeWindow";

const at = (minutes: number) => new Date(Date.UTC(2026, 11, 30, 12, 0) + minutes * 60_000);
const now = at(0);
const reading = (shown: [number, number], visible: [number, number], live = false) => ({
  live,
  shown: { from: at(shown[0]), to: at(shown[1]) },
  visible: { from: at(visible[0]), to: at(visible[1]) },
});

describe("volumeWindow", () => {
  test("is the last hour, or the hour around a moment that never runs past now", () => {
    expect(volumeWindow(now)).toEqual({ from: at(-60), to: now });
    expect(volumeWindow(now, at(-300))).toEqual({ from: at(-330), to: at(-270) });
    expect(volumeWindow(now, at(-10))).toEqual({ from: at(-60), to: now });
  });

  test("keeps up with now while the lines on screen are in the last hour", () => {
    expect(volumeWindow(now, undefined, reading([-60.25, -0.25], [-40, -39]))).toEqual({ from: at(-60), to: now });
  });

  test("stays put while it holds the lines on screen, and moves to them when it does not", () => {
    const shown = { from: at(-330), to: at(-270) };
    expect(volumeWindow(now, at(-300), reading([-330, -270], [-329, -320]))).toEqual(shown);
    expect(volumeWindow(now, at(-300), reading([-330, -270], [-342, -338]))).toEqual({ from: at(-370), to: at(-310) });
  });

  test("grows where the lines on screen span more than half of it, and shrinks back past the next step", () => {
    const day = 24 * 60;
    // Six hours of lines from yesterday: a day around them.
    expect(volumeWindow(now, undefined, reading([-60, 0], [-1800, -1440]))).toEqual({
      from: at(-1620 - day / 2),
      to: at(-1620 + day / 2),
    });
    const sixHours: [number, number] = [-360, 0];
    expect(volumeWindow(now, undefined, reading(sixHours, [-20, 0]))).toEqual({ from: at(-360), to: now });
    expect(volumeWindow(now, undefined, reading([-day, 0], [-20, 0]))).toEqual({ from: at(-60), to: now });
  });

  test("following the log, holds its length at the border and goes back to the hour well below it", () => {
    const live = (visible: number) => volumeWindow(now, undefined, reading([-360, 0], [-visible, 0], true));
    expect([31, 29, 16].map((m) => live(m).from)).toEqual([at(-360), at(-360), at(-360)]);
    expect(live(1)).toEqual({ from: at(-60), to: now });
  });

  test("a longer window follows now in longer steps", () => {
    const day = 24 * 60;
    const shown = { from: at(-day - 5), to: at(-5) };
    expect(volumeWindow(now, undefined, reading([-day - 5, -5], [-600, 0], true))).toEqual(shown);
    expect(volumeWindow(now, undefined, reading([-day - 7, -7], [-600, 0], true)).to).toEqual(now);
  });
});
