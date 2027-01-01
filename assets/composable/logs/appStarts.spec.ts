/**
 * @vitest-environment jsdom
 */
import { describe, expect, test } from "vitest";
import { latestStart, previousStart, readingFrom } from "./appStarts";

const min = (m: number) => Date.UTC(2027, 0, 1, 12, m);
const started = (m: number) => ({ startedAt: new Date(min(m)) });
const deploys = [10, 20, 30].map((m) => ({ at: min(m) }));

describe("latestStart", () => {
  test("is the newest copy's, and skips one that never ran", () => {
    expect(latestStart([started(5), started(9), { startedAt: new Date("0001-01-01T00:00:00Z") }])).toBe(min(9));
    expect(latestStart([{ startedAt: new Date("0001-01-01T00:00:00Z") }])).toBeUndefined();
  });
});

describe("previousStart", () => {
  const latest = min(30) + 1500;

  test("is the deploy before the newest container's own", () => {
    expect(previousStart(deploys, latest)).toBe(min(20));
  });

  test("is the newest container's own deploy once it restarted", () => {
    expect(previousStart(deploys, min(45))).toBe(min(30));
  });

  test("steps back from the start being read", () => {
    expect(previousStart(deploys, latest, min(20))).toBe(min(10));
    expect(previousStart(deploys, latest, min(10))).toBeUndefined();
  });
});

describe("readingFrom", () => {
  const screen = (from: number, to: number) => ({ from: new Date(min(from)), to: new Date(min(to)) });

  test("is nothing while following, however far back a quiet app's screen reaches", () => {
    expect(readingFrom(false, screen(5, 50), undefined)).toBeUndefined();
  });

  test("is the moment opened on while it is on screen, with the lines before it above", () => {
    expect(readingFrom(true, screen(5, 22), min(20))).toBe(min(20));
    // Its container logged a little after it started, and nothing is above.
    expect(readingFrom(true, screen(21, 22), min(20))).toBe(min(20));
  });

  test("is the top line once scrolled away from it", () => {
    expect(readingFrom(true, screen(25, 28), min(20))).toBe(min(25));
    expect(readingFrom(true, screen(5, 8), min(20))).toBe(min(5));
  });
});
