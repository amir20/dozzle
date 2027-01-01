import { describe, expect, test, vi } from "vitest";
import { groupApps } from "@/models/appKey";
import type { ContainerUpdate } from "@/models/ContainerUpdate";
import { containerFixture } from "@/testing/containerFixture";
import { memoryDayOf } from "./memoryDay";

vi.mock("@/stores/config", () => ({ __esModule: true, default: { base: "", hosts: [] }, withBase: (p: string) => p }));

const labels = { "com.docker.compose.project": "shop", "com.docker.compose.service": "web" };
const [app] = groupApps(
  [
    containerFixture({ id: "w1", name: "shop-web-1", labels }),
    containerFixture({ id: "w2", name: "shop-web-2", labels }),
  ],
  { hostName: () => "host", stopped: true },
);
const { host } = app.copies[0];
const history = (containers: Record<string, number[]>) => ({ since: 1000, bucket: 100, containers });

describe("memoryDayOf", () => {
  test("adds up the copies and keeps a gap only where none was recorded", () => {
    expect(app.copies).toHaveLength(2);
    const day = memoryDayOf(app, history({ [`${host}/w1`]: [5, 5, -1, 5], [`${host}/w2`]: [-1, 7, -1, 7] }), [], []);
    expect(day?.usage).toEqual([5, 12, null, 12]);
  });

  test("marks the app's own updates inside the day", () => {
    const update = (name: string, ms: number) =>
      ({ host, name, oldId: `${ms}`, newId: `${ms}n`, at: new Date(ms).toISOString() }) as ContainerUpdate;
    const day = memoryDayOf(
      app,
      history({ [`${host}/w1`]: [1, 2, 3, 4] }),
      [update("shop-web-1", 1300), update("other", 1200), update("shop-web-2", 500)],
      [],
    );
    expect(day?.updates).toEqual([0.75]);
  });

  test("has no line without at least two readings", () => {
    expect(memoryDayOf(app, history({}), [], [])).toBeUndefined();
    expect(memoryDayOf(app, history({ [`${host}/w1`]: [-1, 4] }), [], [])).toBeUndefined();
  });
});
