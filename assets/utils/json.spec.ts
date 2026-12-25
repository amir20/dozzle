import { describe, expect, test } from "vitest";
import { parseLogJson, stringifyLogJson } from "./json";

describe("parseLogJson", () => {
  test("keeps the digits of integers above 2^53", () => {
    const line =
      '{"id":1872934567890123457,"nested":{"ids":[-9007199254740993]},"n":1234567,"s":"1872934567890123458"}';
    const parsed = parseLogJson(line);
    expect(String(parsed.id)).toBe("1872934567890123457");
    expect(parsed.n).toBe(1234567);
    expect(parsed.s).toBe("1872934567890123458");
    expect(stringifyLogJson(parsed)).toBe(line);
  });

  test("leaves decimals and exponents as numbers", () => {
    expect(parseLogJson('{"a":0.12345678901234567,"b":1e30}')).toEqual({ a: 0.12345678901234567, b: 1e30 });
  });

  test("throws on invalid JSON", () => {
    expect(() => parseLogJson("{nope")).toThrow();
  });
});
