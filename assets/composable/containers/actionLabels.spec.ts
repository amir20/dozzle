import { describe, expect, test, vi } from "vitest";

const config = vi.hoisted(() => ({ actionLabels: undefined as string[] | undefined }));
vi.mock("@/stores/config", () => ({ __esModule: true, default: config }));
vi.stubGlobal("config", config);

const { matchesActionLabels } = await import("./actionLabels");

// The same cases as TestMatchesLabelFilter in internal/container: the page hides
// exactly what the server refuses.
describe("matchesActionLabels", () => {
  const project = (p: string) => ({ project: p, tier: "web" });
  const cases: [string, Record<string, string>, string[] | undefined, boolean][] = [
    ["no action_filters", project("a"), undefined, true],
    ["match", project("a"), ["project=a"], true],
    ["wrong value", project("b"), ["project=a"], false],
    ["missing label", {}, ["project=a"], false],
    ["one of several values", project("b"), ["project=a", "project=b"], true],
    ["none of several values", project("c"), ["project=a", "project=b"], false],
    ["key alone asks for the label", project("c"), ["project"], true],
    ["key alone, label missing", { tier: "web" }, ["project"], false],
    ["key alone and a value is that value", project("b"), ["project", "project=a"], false],
    ["every key must match", project("a"), ["project=a", "tier=db"], false],
    ["every key matches", project("a"), ["project=a", "tier=web"], true],
    ["value holding =", { k: "a=b" }, ["k=a=b"], true],
  ];
  test.each(cases)("%s", (_, labels, actionLabels, want) => {
    config.actionLabels = actionLabels;
    expect(matchesActionLabels(labels)).toBe(want);
  });
});
