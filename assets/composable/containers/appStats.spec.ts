/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { effectScope, shallowRef } from "vue";
import { useAppStats } from "./appStats";
import { emptyStat, networkRate, type Container } from "@/models/Container";
import { groupApps, type App } from "@/models/appKey";
import type { ContainerJson } from "@/types/Container";
import { containerFixture } from "@/testing/containerFixture";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [{ id: "localhost", name: "localhost", nCPU: 4, memTotal: 1000 }] },
  withBase: (path: string) => path,
}));

const stat = (cpu: number, memoryUsage: number, rx = 0) => ({
  ...emptyStat(),
  ...{ cpu, memoryUsage, networkRxTotal: rx },
});
const copy = (n: number, stats = [stat(50, 100), stat(100, 100)], init = {}) =>
  containerFixture({
    id: `c${n}`,
    name: `shop-web-${n}`,
    labels: { "com.docker.compose.project": "shop", "com.docker.compose.service": "web" },
    stats,
    ...init,
  });
const appsOf = (...copies: Container[]) => groupApps(copies, { hostName: () => "localhost" });

describe("useAppStats", () => {
  const scope = effectScope();
  const run = (apps: ReturnType<typeof shallowRef<App[]>>) => scope.run(() => useAppStats(() => apps.value!))!;
  beforeEach(() => void vi.useFakeTimers());
  afterEach(() => void vi.useRealTimers());

  test("one copy is its own stats", () => {
    const only = copy(1);
    const apps = shallowRef(appsOf(only));
    expect(run(apps)(apps.value[0])).toBe(only);
  });

  test("copies add up, now and back in time, against what they can use", () => {
    const apps = shallowRef(appsOf(copy(1), copy(2)));
    const total = run(apps)(apps.value[0]);
    expect(total.stat).toMatchObject({ cpu: 200, memoryUsage: 200, memory: 20 });
    expect(total.cpuLimit).toBe(4);
    expect(total.sampledStats).toBe(2);
    expect(total.statsHistory.at(-2)).toMatchObject({ cpu: 100 });
  });

  test("each second takes one new sample, and a stopped copy adds nothing", () => {
    const [a, b] = [copy(1), copy(2)];
    const apps = shallowRef(appsOf(a, b));
    const statsOf = run(apps);
    a.updateStat(stat(300, 400, 50));
    b.state = "exited";
    apps.value = appsOf(a, b);
    vi.advanceTimersByTime(1000);
    const total = statsOf(apps.value[0]);
    expect(total.stat).toMatchObject({ cpu: 300, memoryUsage: 400 });
    expect(total.sampledStats).toBe(3);
    expect(networkRate(total)).toEqual({ rx: 50, tx: 0 });
  });

  test("history that arrives after its copies is added up too", () => {
    const wire = (c: Container) =>
      ({
        ...c,
        name: c.name,
        stats: { ...columns([50, 100]), cpu: [50, 100], memory: [0, 0] },
      }) as unknown as ContainerJson;
    const columns = (v: number[]) =>
      Object.fromEntries(
        ["memoryUsage", "networkRxTotal", "networkTxTotal", "diskReadTotal", "diskWriteTotal"].map((k) => [k, v]),
      );
    const copies = [copy(1, []), copy(2, [])];
    const apps = shallowRef(appsOf(...copies));
    const statsOf = run(apps);
    vi.advanceTimersByTime(1000);
    for (const c of copies) c.applyJSON(wire(c));
    apps.value = appsOf(...copies);
    const total = statsOf(apps.value[0]);
    expect(total.sampledStats).toBe(2);
    expect(total.statsHistory.slice(-2).map((s) => s.cpu)).toEqual([100, 200]);
  });

  test("a new copy starts the total over, so what it already sent is not a burst", () => {
    const apps = shallowRef(appsOf(copy(1), copy(2)));
    const statsOf = run(apps);
    apps.value = appsOf(copy(1), copy(2), copy(3, [stat(0, 0, 9000), stat(0, 0, 9000)]));
    vi.advanceTimersByTime(1000);
    const total = statsOf(apps.value[0]);
    expect(total.id).toBe("c1,c2,c3");
    expect(networkRate(total)).toEqual({ rx: 0, tx: 0 });
  });
});
