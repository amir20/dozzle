/**
 * @vitest-environment jsdom
 */
import { describe, expect, test } from "vitest";
import { allStarts, latestStart, readingFrom, startBefore } from "./appStarts";

const min = (m: number) => Date.UTC(2027, 0, 1, 12, m);
const started = (m: number) => ({ startedAt: new Date(min(m)) });
const created = [10, 20, 30].map(min);

test("latestStart is the newest copy's, and skips one that never ran", () => {
  expect(latestStart([started(5), started(9), { startedAt: new Date("0001-01-01T00:00:00Z") }])).toBe(min(9));
  expect(latestStart([{ startedAt: new Date("0001-01-01T00:00:00Z") }])).toBeUndefined();
});

describe("allStarts", () => {
  test("has the newest container once", () => {
    expect(allStarts(created, min(30) + 1500)).toEqual([min(10), min(20), min(30) + 1500]);
  });

  test("has it twice once it restarted", () => {
    expect(allStarts(created, min(45))).toEqual([...created, min(45)]);
  });

  test("keeps two updates right after each other", () => {
    expect(allStarts([min(10), min(29), min(30)], min(30) + 100)).toEqual([min(10), min(29), min(30) + 100]);
  });
});

describe("startBefore", () => {
  const latest = min(30) + 1500;
  const starts = allStarts(created, latest);

  test("is the start of the container being read", () => {
    expect(startBefore(starts, undefined)).toBe(latest);
    expect(startBefore(starts, min(25))).toBe(min(20));
  });

  test("steps back from a start", () => {
    expect(startBefore(starts, latest)).toBe(min(20));
    expect(startBefore(starts, min(20))).toBe(min(10));
    expect(startBefore(starts, min(10))).toBeUndefined();
  });
});

describe("readingFrom", () => {
  const screen = (from: number, to: number) => ({ from: new Date(min(from)), to: new Date(min(to)) });

  test("is nothing while following, however far back a quiet app's screen reaches", () => {
    expect(readingFrom(false, screen(5, 50), undefined)).toBeUndefined();
  });

  test("is the moment opened on while it is on screen, with the lines before it above", () => {
    expect(readingFrom(true, screen(5, 22), min(20))).toBe(min(20));
    // Nothing is above its container's first line, however late that came.
    expect(readingFrom(true, screen(23, 25), min(20), min(23))).toBe(min(20));
  });

  test("is the top line once scrolled away from it", () => {
    expect(readingFrom(true, screen(21, 28), min(20))).toBe(min(21));
    expect(readingFrom(true, screen(24, 28), min(20), min(23))).toBe(min(24));
    expect(readingFrom(true, screen(5, 8), min(20))).toBe(min(5));
  });
});
