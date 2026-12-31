import { describe, expect, test } from "vitest";
import { volumeWindow } from "./volumeWindow";

const at = (minutes: number) => new Date(Date.UTC(2026, 11, 30, 12, 0) + minutes * 60_000);
const now = at(0);
const reading = (shown: [number, number], visible: [number, number]) => ({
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
});
