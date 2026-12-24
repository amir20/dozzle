import { describe, expect, test } from "vitest";
import { createLogHints } from "./exprEditor";

function inserted(key: string) {
  const hint = createLogHints([key]).find((h) => h.label === `message.${key}`);
  return hint?.apply ?? hint?.label;
}

describe("createLogHints", () => {
  test.each(["status", "user_id", "_hidden", "http2"])("inserts %s as a plain field", (key) => {
    expect(inserted(key)).toBe(`message.${key}`);
  });

  test.each([
    ["log.level", 'message["log.level"]'],
    ["content-type", 'message["content-type"]'],
    ["@timestamp", 'message["@timestamp"]'],
    ["2xx", 'message["2xx"]'],
    ["user id", 'message["user id"]'],
    ['a"b\\c', 'message["a\\"b\\\\c"]'],
  ])("inserts %s in brackets", (key, expected) => {
    expect(inserted(key)).toBe(expected);
  });
});
