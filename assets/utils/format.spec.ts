import { describe, expect, test } from "vitest";
import { formatAgo, formatBytes, formatRate, stripVersion, hashCode, isolate } from "./format";

describe("formatBytes", () => {
  test("zero bytes", () => {
    expect(formatBytes(0)).toBe("0 Bytes");
    expect(formatBytes(0, { short: true })).toBe("0B");
  });

  test("bytes under 1KB", () => {
    expect(formatBytes(512)).toBe("512 Bytes");
    expect(formatBytes(512, { short: true })).toBe("512B");
  });

  test("scales to KB/MB/GB", () => {
    expect(formatBytes(1024)).toBe("1 KB");
    expect(formatBytes(1024, { short: true })).toBe("1K");
    expect(formatBytes(1024 * 1024)).toBe("1 MB");
    expect(formatBytes(1024 * 1024, { short: true })).toBe("1M");
    expect(formatBytes(1024 * 1024 * 1024)).toBe("1 GB");
  });

  test("honors decimals option", () => {
    expect(formatBytes(1500)).toBe("1.46 KB");
    expect(formatBytes(1500, { decimals: 0 })).toBe("1 KB");
    expect(formatBytes(1500, { decimals: 1 })).toBe("1.5 KB");
  });

  test("negative decimals clamp to zero", () => {
    expect(formatBytes(1500, { decimals: -3 })).toBe("1 KB");
  });

  test("rounding up to the next unit promotes instead of showing 1024 of the old one", () => {
    expect(formatBytes(1048575)).toBe("1 MB");
    expect(formatBytes(1073741823)).toBe("1 GB");
    expect(formatBytes(1048575, { short: true, decimals: 0 })).toBe("1M");
    expect(formatRate(1048575)).toBe("1M/s");
  });

  test("sizes outside the unit table do not throw", () => {
    expect(formatBytes(0.5)).toBe("0.5 Bytes");
    expect(formatBytes(1024 ** 9)).toBe("1024 YB");
    expect(formatBytes(Number.NaN)).toBe("0 Bytes");
    expect(formatBytes(Number.POSITIVE_INFINITY, { short: true })).toBe("0B");
  });

  test("negative sizes keep their sign", () => {
    expect(formatBytes(-1048575)).toBe("-1 MB");
    expect(formatBytes(-512, { short: true })).toBe("-512B");
  });
});

describe("stripVersion", () => {
  test("removes tag", () => {
    expect(stripVersion("nginx:1.25")).toBe("nginx");
  });

  test("leaves untagged image unchanged", () => {
    expect(stripVersion("nginx")).toBe("nginx");
  });

  test("keeps a registry port and drops only the tag", () => {
    expect(stripVersion("registry:5000/img:tag")).toBe("registry:5000/img");
    expect(stripVersion("registry:5000/team/img")).toBe("registry:5000/team/img");
    expect(stripVersion("ghcr.io/amir20/dozzle:v11")).toBe("ghcr.io/amir20/dozzle");
  });

  test("drops a digest, with or without a tag", () => {
    const digest = "sha256:" + "a".repeat(64);
    expect(stripVersion(`nginx@${digest}`)).toBe("nginx");
    expect(stripVersion(`registry:5000/img:tag@${digest}`)).toBe("registry:5000/img");
  });
});

describe("hashCode", () => {
  test("empty string is zero", () => {
    expect(hashCode("")).toBe(0);
  });

  test("is deterministic", () => {
    expect(hashCode("dozzle")).toBe(hashCode("dozzle"));
  });

  test("differs for different input", () => {
    expect(hashCode("a")).not.toBe(hashCode("b"));
  });
});

describe("formatAgo", () => {
  test("seconds under a minute, then minutes with any leftover seconds", () => {
    expect(formatAgo(0)).toBe("-0s");
    expect(formatAgo(45_400)).toBe("-45s");
    expect(formatAgo(240_000)).toBe("-4m");
    expect(formatAgo(750_000)).toBe("-12m 30s");
  });
});

describe("isolate", () => {
  test("wraps a value in first-strong isolates and drops a missing one", () => {
    expect(isolate("api-v2/")).toBe("⁨api-v2/⁩");
    expect(isolate(3)).toBe("⁨3⁩");
    expect(isolate(undefined)).toBe("");
  });
});
