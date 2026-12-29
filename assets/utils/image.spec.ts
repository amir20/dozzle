import { describe, expect, test } from "vitest";
import { rankTags, searchTags, shortImageRef, splitImageTag, stripImageDigest } from "./image";

const digest = "sha256:" + "a".repeat(64);

describe("stripImageDigest", () => {
  test("drops the digest and keeps the rest", () => {
    expect(stripImageDigest(`ghcr.io/amir20/dozzle:v11.3.1@${digest}`)).toBe("ghcr.io/amir20/dozzle:v11.3.1");
    expect(stripImageDigest("nginx:1.27")).toBe("nginx:1.27");
  });
});

describe("shortImageRef", () => {
  test.each([
    ["ghcr.io/amir20/dozzle:v11.3.1", "dozzle:v11.3.1"],
    [`ghcr.io/amir20/dozzle:v11.3.1@${digest}`, "dozzle:v11.3.1"],
    [`nginx@${digest}`, "nginx"],
    ["docker.io/library/nginx:1.27", "nginx:1.27"],
    ["victoriametrics/victoria-metrics:v1.153.0", "victoria-metrics:v1.153.0"],
    ["registry:5000/team/app:2", "app:2"],
    ["localhost:5001/testapp:latest", "testapp:latest"],
    ["amir20/doligence-ui", "doligence-ui"],
    ["postgres:18.6-alpine", "postgres:18.6-alpine"],
  ])("%s -> %s", (image, expected) => {
    expect(shortImageRef(image)).toBe(expected);
  });

  test("shortens a bare image id like docker ps does", () => {
    const id = "87b64a8d47e58e8610089d4f76b7d4a0f908bd7717112f03610e6ae6b046d849";
    expect(shortImageRef(`sha256:${id}`)).toBe("87b64a8d47e5");
    expect(shortImageRef(id)).toBe("87b64a8d47e5");
  });

  test("returns empty for a missing image", () => {
    expect(shortImageRef("")).toBe("");
    expect(shortImageRef(undefined)).toBe("");
  });
});

describe("splitImageTag", () => {
  test.each([
    ["nginx", "nginx", "latest"],
    ["nginx:1.25@sha256:abc", "nginx", "1.25"],
    ["localhost:5000/team/app", "localhost:5000/team/app", "latest"],
    ["localhost:5000/team/app:v1", "localhost:5000/team/app", "v1"],
  ])("splits %s", (image, name, tag) => {
    expect(splitImageTag(image)).toEqual({ name, tag });
  });
});

describe("tag suggestions", () => {
  const tags = [
    "1.10",
    "1.28.3-alpine",
    "1.9-alpine",
    "1.10-alpine",
    "1.28-alpine",
    "1.10-perl",
    "alpine",
    "latest",
    "v2",
  ];

  test("leads with tags written like the current one, newest first", () => {
    expect(rankTags(tags, "1.9-alpine").slice(0, 4)).toEqual([
      "1.28.3-alpine",
      "1.28-alpine",
      "1.10-alpine",
      "1.9-alpine",
    ]);
  });

  test("leads with plain versions from a tag without one", () => {
    expect(rankTags(tags, "latest").slice(0, 2)).toEqual(["v2", "1.10"]);
  });

  test("finds what was typed anywhere, at the start first", () => {
    expect(searchTags(rankTags(tags, "latest"), "ALP")).toEqual([
      "alpine",
      "1.28.3-alpine",
      "1.28-alpine",
      "1.10-alpine",
      "1.9-alpine",
    ]);
  });
});
