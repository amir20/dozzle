/**
 * @vitest-environment jsdom
 */
import { describe, expect, test, vi } from "vitest";
import type { Container } from "@/models/Container";
import { appKey, groupApps } from "@/models/appKey";
import { containerFixture } from "@/testing/containerFixture";
import { appRows, byRunningThenLabel, soleApp, withProject } from "./sidebarApps";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [] },
  withBase: (path: string) => path,
}));

type Init = Parameters<typeof containerFixture>[0];
const web = (n: number, init: Init = {}) =>
  containerFixture({
    id: `web-${n}`,
    name: `shop-web-${n}`,
    host: "h",
    labels: { "com.docker.compose.project": "shop", "com.docker.compose.service": "web" },
    ...init,
  });
const task = (id: string, slot: number, init: Init = {}) =>
  containerFixture({
    id,
    host: "h",
    labels: {
      "com.docker.swarm.service.name": "shop_api",
      "com.docker.stack.namespace": "shop",
      "com.docker.swarm.service.id": "service",
      "com.docker.swarm.task.id": id,
      "com.docker.swarm.task.name": `shop_api.${slot}.${id}`,
    },
    ...init,
  });

const rows = (containers: Container[], stopped = false) =>
  appRows(groupApps(containers, { hostName: () => undefined, stopped }), "h", stopped);

test("outside its group, a service names its project and a container keeps its own name", () => {
  expect(withProject(rows([web(1), web(2)])[0]).label).toBe("shop/web");
  expect(withProject(rows([web(1)])[0]).label).toBe("shop-web-1");
  // Without the id of its task, which is long and new after every update.
  expect(withProject(rows([task("g2nvqej3pqziln5h42ag2lz73", 1)])[0]).label).toBe("shop_api.1");
});

describe("appRows", () => {
  test("copies share a row, and one copy keeps its own name", () => {
    const list = rows([web(1), web(2), containerFixture({ id: "r", name: "redis", host: "h" })]);
    expect(list.map(({ label, count }) => [label, count])).toEqual([
      ["web", 2],
      ["redis", 1],
    ]);
    expect(rows([web(1)])[0].label).toBe("shop-web-1");
  });

  test("a task that keeps crashing speaks for its service, and counts", () => {
    for (const stopped of [false, true]) {
      const [row] = rows([task("a", 1), task("b", 2, { state: "restarting" })], stopped);
      expect([row.count, row.lead.id]).toEqual([2, "b"]);
    }
  });

  test("lists what runs on the host, and what stopped once asked", () => {
    const containers = [web(1, { state: "exited" }), containerFixture({ id: "x", name: "away", host: "other" })];
    expect(rows(containers)).toEqual([]);
    expect(rows(containers, true).map((r) => r.label)).toEqual(["shop-web-1"]);
  });

  test("the copy in trouble leads, even one the list itself leaves out", () => {
    const [restarting] = rows([web(1), web(2, { state: "restarting" })]);
    expect(restarting.lead.id).toBe("web-2");
    expect(restarting.visible.map((c) => c.id)).toEqual(["web-1", "web-2"]);

    const [failed] = rows([web(1), web(2, { state: "exited", exitCode: 1 })]);
    expect(failed.lead.id).toBe("web-2");
    expect(failed.visible.map((c) => c.id)).toEqual(["web-1"]);
  });

  test.each(["restarting", "paused"] as const)("a %s app keeps its place", (state) => {
    const list = (state: "running" | "restarting" | "paused") =>
      rows([
        containerFixture({ id: "b", name: "beta", host: "h" }),
        containerFixture({ id: "a", name: "alpha", host: "h", state }),
      ])
        .sort(byRunningThenLabel)
        .map((r) => r.label);
    expect(list("running")).toEqual(["alpha", "beta"]);
    expect(list(state)).toEqual(["alpha", "beta"]);
  });

  test("tasks an update replaced are not copies, and fold as past ones", () => {
    const [row] = rows([task("new", 1), task("old", 1, { state: "exited" })], true);
    expect(row).toMatchObject({ label: "shop_api.1", count: 1, names: ["shop_api.1"] });
    expect(row.past.map((c) => c.id)).toEqual(["old"]);
  });

  test("a service counts its copies on every host but is led by one here", () => {
    const [row] = rows([task("here", 1), task("there", 2, { host: "other", health: "unhealthy" })]);
    expect(row).toMatchObject({ label: "api", count: 2 });
    expect(row.lead.id).toBe("here");
  });
});

describe("soleApp", () => {
  const pod = (pod: string, name: string) =>
    containerFixture({
      id: `shop:${pod}:${name}`,
      labels: { "@k8s.namespace": "shop", "@k8s.workload.kind": "Deployment", "@k8s.workload.name": "web" },
    });
  const sole = (owned: Container[], all = owned) => {
    const apps = groupApps(all, { hostName: () => undefined });
    return soleApp(owned, (c) => apps.find((a) => a.key === appKey(c)))?.name;
  };

  test("a workload of one container per pod is one app", () => {
    expect(sole([pod("a", "web"), pod("b", "web")])).toBe("web");
  });

  test("none with a sidecar, or when it owns only some of the copies", () => {
    expect(sole([pod("a", "web"), pod("a", "proxy")])).toBeUndefined();
    expect(sole([pod("a", "web")], [pod("a", "web"), pod("b", "web")])).toBeUndefined();
  });
});
