import { describe, expect, test } from "vitest";
import { LoggedNumber, parseLogJson } from "./json";

describe("parseLogJson", () => {
  test.each([
    '{"id":1872934567890123457,"nested":{"ids":[-9007199254740993]},"n":1234567,"s":"1872934567890123458"}',
    '{"price":10.50,"ratio":1.0,"big":1e3,"exp":1.5E+10,"zero":-0,"tiny":0.0000001,"long":123456789.1234567891}',
  ])("prints every number as it was logged: %s", (line) => {
    expect(JSON.stringify(parseLogJson(line))).toBe(line);
  });

  test("a changed number still counts as one", () => {
    const { price, n } = parseLogJson('{"price":10.50,"n":10.5}');
    expect(price).toBeInstanceOf(LoggedNumber);
    expect(`${price}`).toBe("10.50");
    expect(Number(price)).toBe(10.5);
    expect(n).toBe(10.5);
  });

  test("throws on invalid JSON", () => {
    expect(() => parseLogJson("{nope")).toThrow();
  });
});
