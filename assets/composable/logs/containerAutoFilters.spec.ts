import { describe, expect, test } from "vitest";
import { autoFilterAllows, parseContainerAutoFilter } from "./containerAutoFilters";

describe("container auto filters", () => {
  test("excludes matching lines unless the label is absent", () => {
    const filter = parseContainerAutoFilter({ "dev.dozzle.filter.exclude": "/v1/metrics" })!;
    expect(autoFilterAllows(filter, 'GET /v1/metrics 200')).toBe(false);
    expect(autoFilterAllows(filter, "GET /health 200")).toBe(true);
    expect(parseContainerAutoFilter({})).toBeUndefined();
  });

  test("include narrows the lines and exclude still wins", () => {
    const filter = parseContainerAutoFilter({
      "dev.dozzle.filter.include": "error|warn",
      "dev.dozzle.filter.exclude": "health",
    })!;
    expect(autoFilterAllows(filter, "error: db down")).toBe(true);
    expect(autoFilterAllows(filter, "info: started")).toBe(false);
    expect(autoFilterAllows(filter, "warn: health failed")).toBe(false);
  });

  test("ignores invalid patterns instead of hiding logs", () => {
    const filter = parseContainerAutoFilter({
      "dev.dozzle.filter.exclude": "(",
      "dev.dozzle.filter.include": "ok",
    })!;
    expect(autoFilterAllows(filter, "not ok")).toBe(false);
    expect(autoFilterAllows(filter, "ok")).toBe(true);
    expect(parseContainerAutoFilter({ "dev.dozzle.filter.exclude": "(" })).toBeUndefined();
  });
});
