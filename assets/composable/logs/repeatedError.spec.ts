/**
 * @vitest-environment jsdom
 */
import { describe, expect, test, vi } from "vitest";
import { ComplexLogEntry, SimpleLogEntry, type Level } from "@/models/LogEntry";
import { errorKey, findRepeatedError, nextRepeatedError, REPEATED_ERROR_MIN } from "./repeatedError";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [] },
  withBase: (p: string) => p,
}));

let id = 0;
const line = (message: string, level: Level = "error", container = "c1") =>
  new SimpleLogEntry(message, container, ++id, new Date(id), level, "stdout", message);
const times = (n: number, make: (i: number) => SimpleLogEntry) => Array.from({ length: n }, (_, i) => make(i));

describe("repeatedError", () => {
  test("the same error with another id, count or address is one error", () => {
    const a = errorKey(line("timeout after 30ms from 10.0.0.4:5432 req 7f3a9c1e2b"));
    expect(errorKey(line("timeout after 912ms from 10.0.0.9:5432 req 01ab44ce9f"))).toBe(a);
    expect(errorKey(line("refused by 10.0.0.4:5432"))).not.toBe(a);
    expect(errorKey(line("timeout after 30ms from 10.0.0.4:5432 req 7f3a9c1e2b", "error", "c2"))).not.toBe(a);
  });

  test("only errors count", () => {
    expect(findRepeatedError(times(50, () => line("slow query", "warn")))).toBeUndefined();
    expect(findRepeatedError(times(50, () => line("GET /", "info")))).toBeUndefined();
    expect(findRepeatedError(times(REPEATED_ERROR_MIN, () => line("boom", "fatal")))?.count).toBe(REPEATED_ERROR_MIN);
  });

  test("structured lines count by what they say, not their other fields", () => {
    const entries = times(REPEATED_ERROR_MIN, () => line("x")).map(
      (_, i) =>
        new ComplexLogEntry({ msg: "refused", order: `o-${i}` }, "c1", ++id, new Date(id), "error", "stdout", ""),
    );
    expect(findRepeatedError(entries)?.count).toBe(REPEATED_ERROR_MIN);
  });

  test("below the minimum there is no offer, and the most frequent error wins", () => {
    const few = times(REPEATED_ERROR_MIN - 1, () => line("rare"));
    expect(findRepeatedError(few)).toBeUndefined();
    const many = times(REPEATED_ERROR_MIN + 5, () => line("often"));
    const found = findRepeatedError([...many, ...times(REPEATED_ERROR_MIN, () => line("also"))]);
    expect(found).toMatchObject({ count: REPEATED_ERROR_MIN + 5, line: many.at(-1) });
  });

  test("an offer stays under its line until that line is gone", () => {
    const lines = times(REPEATED_ERROR_MIN, () => line("boom"));
    const held = findRepeatedError(lines);
    const more = nextRepeatedError([...lines, line("boom")], held);
    expect(more).toMatchObject({ count: REPEATED_ERROR_MIN + 1, line: held!.line });
    // Dipping under the minimum as old lines drop off does not blink it away.
    expect(nextRepeatedError(lines.slice(3), held)?.line).toBe(held!.line);
    expect(nextRepeatedError([line("fine", "info")], held)).toBeUndefined();
  });

  test("a structured offer holds though every render builds its lines anew", () => {
    const render = (n: number) =>
      Array.from(
        { length: n },
        (_, i) => new ComplexLogEntry({ msg: "refused" }, "c1", i + 1, new Date(i + 1), "error", "stdout", ""),
      );
    const held = findRepeatedError(render(REPEATED_ERROR_MIN));
    const next = render(REPEATED_ERROR_MIN + 1);
    // The list finds its row by the entry it draws, so the held line has to be this render's.
    expect(nextRepeatedError(next, held)?.line).toBe(next[REPEATED_ERROR_MIN - 1]);
  });
});
