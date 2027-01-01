/**
 * @vitest-environment jsdom
 */
import { describe, expect, test, vi } from "vitest";
import type { RemovedContainer } from "@/types/generated/container";
import type { AppRow } from "@/composable/nav/sidebarApps";
import type { Container } from "@/models/Container";
import { containerFixture } from "@/testing/containerFixture";
import { foldRemoved, groupByName, mergeRemoved, type NameRow } from "./removedHistory";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [] },
  withBase: (path: string) => path,
}));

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
  const row = (names: string[], past: Container[] = []) => ({ names, past }) as unknown as AppRow;
  const ids = (rows: NameRow[]) =>
    rows.map(({ item, copies }) => [(item as RemovedContainer).id, copies.map((c) => c.id)]);

  test("folds removed copies under the app of their name, one row per removed-only name", () => {
    const live = [row(["api"])];
    const removed = [
      r("api-old", 3, { name: "api" }),
      r("job-1", 1, { name: "job" }),
      r("job-2", 2, { name: "job", exitCode: 1 }),
      r("web-1", 4, { name: "web" }),
    ];
    const { rows, shown, folded } = groupByName(live, removed, 5);
    expect(rows).toEqual([{ kind: "live", item: live[0], copies: [removed[0]] }]);
    // job's newest copy heads its row; the crashed one folds under it.
    expect(ids(shown)).toEqual([
      ["job-1", ["job-2"]],
      ["web-1", []],
    ]);
    expect(folded).toBe(0);
  });

  test("an app takes the removed copies of all its names, newest first and after its stopped tasks", () => {
    const task = containerFixture({ id: "task", state: "exited" });
    const removed = [
      r("one-old", 9, { name: "app_api.1" }),
      r("two-old", 3, { name: "app_api.2.k9rf95ejtxw20cizec02oqi5a" }),
    ];
    const { rows, shown } = groupByName([row(["app_api.1", "app_api.2"], [task])], removed, 5);
    expect(rows[0].copies.map((c) => c.id)).toEqual(["task", "two-old", "one-old"]);
    expect(shown).toEqual([]);
  });
});
