/**
 * @vitest-environment jsdom
 */
import { describe, expect, test, vi } from "vitest";
import { flushPromises } from "@vue/test-utils";
import { effectScope, ref, shallowRef } from "vue";
import { groupApps, type App } from "@/models/appKey";
import type { ContainerUpdate } from "@/models/ContainerUpdate";
import { containerFixture } from "@/testing/containerFixture";
import { memoryDayOf, useMemoryDays } from "./memoryDay";

vi.mock("@/stores/config", () => ({ __esModule: true, default: { base: "", hosts: [] }, withBase: (p: string) => p }));
vi.mock("@/composable/cloud/cloudSurface", () => ({ useCloudSurface: () => ({ linked: ref(true) }) }));
vi.mock("@/stores/container", () => ({ useContainerStore: () => ({ recentUpdates: ref([]) }) }));
vi.mock("@/composable/cloud/recentDeploys", async (original) => ({
  ...(await original<object>()),
  useRecentDeploys: () => ({ cloudDeploys: ref([]) }),
}));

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

test("the day is asked for once there are apps, not before", async () => {
  const fetchMock = vi.fn().mockImplementation(async () => new Response(JSON.stringify(history({}))));
  vi.stubGlobal("fetch", fetchMock);
  const apps = shallowRef<App[]>([]);
  const scope = effectScope();
  scope.run(() => useMemoryDays(() => apps.value));
  await flushPromises();
  expect(fetchMock).not.toHaveBeenCalled();

  apps.value = [app];
  await flushPromises();
  expect(fetchMock).toHaveBeenCalledOnce();
  scope.stop();
  vi.unstubAllGlobals();
});
