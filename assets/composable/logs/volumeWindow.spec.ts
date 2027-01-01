import { describe, expect, test } from "vitest";
import { fillsTooLittle, fromFirstLine, shareBefore, stripStart, timeAtShare } from "./volumeWindow";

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

test("counts again when the lines fill under a third of it, but not once it is as short as it gets", () => {
  const zeros = (n: number) => Array(n).fill(0);
  const again = (h: ReturnType<typeof counts>) => fillsTooLittle(fromFirstLine(h), h);
  expect(again(counts([...zeros(8), 1, 1]))).toBe(true);
  expect(again(counts([...zeros(5), 1, 1, 1, 1, 1]))).toBe(false);
  expect(again(counts(zeros(10)))).toBe(false);
  expect(again({ ...counts([...zeros(119), 1]), width: 1000 })).toBe(false);
});

describe("the place in the log, by lines", () => {
  // A burst, two quiet minutes, and a last minute that is half over.
  const h = counts([60, 0, 0, 40]);
  const now = at(3.5);

  test.each([
    [-1, 0],
    [0.5, 0.3],
    [2, 0.6],
    [3.25, 0.8],
    [3.5, 1],
    [9, 1],
  ])("%d minutes in has %d of the lines before it", (minutes, share) => {
    expect(shareBefore(h, now, at(minutes))).toBeCloseTo(share);
  });

  test("goes back to the moment, past the quiet", () => {
    expect(timeAtShare(h, now, 0)).toEqual(at(0));
    expect(timeAtShare(h, now, 0.3)).toEqual(at(0.5));
    expect(timeAtShare(h, now, 0.6)).toEqual(at(3));
    expect(timeAtShare(h, now, 0.8)).toEqual(at(3.25));
    expect(timeAtShare(h, now, 1)).toEqual(now);
  });
});
