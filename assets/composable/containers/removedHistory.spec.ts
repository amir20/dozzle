/**
 * @vitest-environment jsdom
 */
import { describe, expect, test } from "vitest";
import type { RemovedContainer } from "@/types/generated/container";
import { foldRemoved, groupByName, mergeRemoved } from "./removedHistory";

const r = (id: string, minutesAgo: number, extra: Partial<RemovedContainer> = {}): RemovedContainer => ({
  id,
  name: id,
  host: "h",
  image: "i",
  finishedAt: "",
  removedAt: new Date(Date.UTC(2026, 11, 20, 12) - minutesAgo * 60_000).toISOString(),
  ...extra,
});

describe("foldRemoved", () => {
  test("keeps five, crashed first then newest, and counts the rest", () => {
    const rows = [
      r("a", 1),
      r("b", 2),
      r("oom", 50, { oomKilled: true }),
      r("c", 3),
      r("exit1", 40, { exitCode: 1 }),
      r("clean", 4, { exitCode: 0 }),
      r("d", 5),
    ];
    const { shown, folded } = foldRemoved(rows, 5);
    expect(shown.map((x) => x.id)).toEqual(["exit1", "oom", "a", "b", "c"]);
    expect(folded).toBe(2);
  });

  test("five or fewer fold nothing", () => {
    expect(foldRemoved([r("a", 1), r("b", 2)], 5).folded).toBe(0);
  });
});

describe("mergeRemoved", () => {
  test("one row per id, the store's record winning, newest first", () => {
    const local = r("x", 1, { exitCode: 137 });
    const merged = mergeRemoved([local], [r("x", 9, { fromCloud: true }), r("y", 5)]);
    expect(merged.map((m) => m.id)).toEqual(["x", "y"]);
    expect(merged[0]).toBe(local);
  });
});

describe("groupByName", () => {
  test("folds copies under the live row of their name, one row per removed-only name", () => {
    const live = [{ name: "api", state: "running" }];
    const removed = [
      r("api-old", 3, { name: "api" }),
      r("job-1", 1, { name: "job" }),
      r("job-2", 2, { name: "job", exitCode: 1 }),
      r("web-1", 4, { name: "web" }),
    ];
    const { rows, shown, folded } = groupByName(live, removed, 5);
    expect(rows).toEqual([{ kind: "live", item: live[0], copies: [removed[0]] }]);
    // job's newest copy heads its row; the crashed one folds under it.
    expect(
      shown.map((s) => [(s.item as RemovedContainer).id, s.copies.map((c) => (c as RemovedContainer).id)]),
    ).toEqual([
      ["job-1", ["job-2"]],
      ["web-1", []],
    ]);
    expect(folded).toBe(0);
  });

  test("a stopped container of a running name folds under it, ahead of removed copies", () => {
    // Running first, as the sidebar sorts them; swarm task names share their base name.
    const live = [
      { name: "app_api.1", state: "running" },
      { name: "app_ui.1", state: "running" },
      { name: "app_api.1", state: "exited" },
    ];
    const removed = [r("api-old", 3, { name: "app_api.1" })];
    const { rows, shown } = groupByName(live, removed, 5);
    expect(rows).toEqual([
      { kind: "live", item: live[0], copies: [live[2], removed[0]] },
      { kind: "live", item: live[1], copies: [] },
    ]);
    expect(shown).toEqual([]);
  });

  test("running replicas of one name keep a row each", () => {
    const live = [
      { name: "web", state: "running" },
      { name: "web", state: "running" },
      { name: "web", state: "exited" },
    ];
    const { rows } = groupByName(live, [r("web-old", 1, { name: "web" })], 5);
    expect(rows.map((row) => row.copies.length)).toEqual([2, 0]);
    expect(rows.map((row) => row.item)).toEqual([live[0], live[1]]);
  });
});
