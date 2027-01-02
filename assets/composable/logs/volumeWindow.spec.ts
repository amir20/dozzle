import { describe, expect, test } from "vitest";
import { axisTimes, fillsTooLittle, fromFirstLine, stripStart, widerBars } from "./volumeWindow";

const at = (minutes: number) => new Date(Date.UTC(2026, 11, 30, 12, 0) + minutes * 60_000);
const counts = (total: number[]) => ({ start: at(0), width: 60_000, total, errors: total.map((n) => (n ? 1 : 0)) });

test("the strip starts at the oldest line, and is never only seconds long", () => {
  expect(stripStart(+at(-90), +at(0))).toBe(+at(-90));
  expect(stripStart(+at(-1), +at(0))).toBe(+at(-2));
});

describe("fromFirstLine", () => {
  test("leaves out the empty time before the first line, and only that", () => {
    expect(fromFirstLine(counts([0, 0, 3, 0, 5]))).toMatchObject({ start: at(2), total: [3, 0, 5], errors: [1, 0, 1] });
  });

  test("leaves out what the server did not count", () => {
    const h = { ...counts([4, 2, 0, 5]), scannedFrom: at(1.5) };
    expect(fromFirstLine(h)).toMatchObject({ start: at(1), total: [2, 0, 5] });
  });

  test("still finds the lines when the count stopped short within the last bar", () => {
    const h = { ...counts([...Array(11).fill(0), 9]), scannedFrom: at(12) };
    expect(fromFirstLine(h)).toMatchObject({ start: at(11), total: [9] });
    expect(fillsTooLittle(fromFirstLine(h), h)).toBe(true);
  });

  test("keeps counts that start with a line, or have none", () => {
    for (const h of [counts([1, 0]), counts([0, 0])]) expect(fromFirstLine(h)).toBe(h);
  });
});

test("counts again when the lines fill under a quarter of it, but not once it is as short as it gets", () => {
  const zeros = (n: number) => Array(n).fill(0);
  const again = (h: ReturnType<typeof counts>) => fillsTooLittle(fromFirstLine(h), h);
  expect(again(counts([...zeros(8), 1, 1]))).toBe(true);
  expect(again(counts([...zeros(5), 1, 1, 1, 1, 1]))).toBe(false);
  expect(again(counts(zeros(10)))).toBe(false);
  expect(again({ ...counts([...zeros(119), 1]), width: 1000 })).toBe(false);
});

describe("widerBars", () => {
  test("adds the bars up on round times, so they stay the same when the counts move on", () => {
    const hour = (h: number, total: number[]) => ({ ...counts(total), start: at(h * 60), width: 3_600_000 });
    // 13:00 to 18:00 by three: 12-15, 15-18, 18-21.
    expect(widerBars(hour(1, [1, 2, 3, 4, 5, 6]), 3)).toMatchObject({ start: at(0), total: [3, 12, 6] });
    expect(widerBars(hour(2, [2, 3, 4, 5, 6, 7]), 3)).toMatchObject({ start: at(0), total: [2, 12, 13] });
  });

  test("leaves bars that are wide enough alone", () => {
    const h = counts([1, 2]);
    expect(widerBars(h, 1)).toBe(h);
  });
});

test("names round clock times, and days by their middle", () => {
  const clock = axisTimes(+at(-95), +at(0), 25 * 60_000);
  expect(clock).toEqual([-90, -60, -30, 0].map((m) => ({ at: +at(m), day: false })));
  const days = axisTimes(+at(-3 * 24 * 60), +at(0), 20 * 3_600_000);
  expect(days.map(({ at, day }) => [new Date(at).getDate(), new Date(at).getHours(), day])).toEqual([
    [27, 12, true],
    [28, 12, true],
    [29, 12, true],
    [30, 12, true],
  ]);
});

test("starts each day's clock times at its own midnight when the clocks change", () => {
  const zone = process.env.TZ;
  process.env.TZ = "America/New_York";
  try {
    const from = +new Date(2026, 2, 8);
    const hours = axisTimes(from, from + 44 * 3_600_000, 6 * 3_600_000).map(({ at }) => new Date(at).getHours());
    expect(hours).toEqual([0, 7, 13, 0, 6, 12, 18]);
  } finally {
    process.env.TZ = zone;
  }
});
