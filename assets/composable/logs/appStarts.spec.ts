/**
 * @vitest-environment jsdom
 */
import { describe, expect, test } from "vitest";
import { latestStart, previousStart } from "./appStarts";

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
    expect(previousStart(deploys, latest, min(50))).toBe(min(20));
  });

  test("is the newest container's own deploy once it restarted", () => {
    expect(previousStart(deploys, min(45), min(50))).toBe(min(30));
  });

  test("steps back from the start being read", () => {
    expect(previousStart(deploys, latest, min(20) + 200, min(20))).toBe(min(10));
    expect(previousStart(deploys, latest, min(10) + 200, min(10))).toBeUndefined();
  });
});
