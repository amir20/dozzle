/** @vitest-environment jsdom */
import { describe, expect, test } from "vitest";
import cases from "../../internal/container/app_key_cases.json";
import type { ContainerState } from "@/types/Container";
import { containerFixture } from "@/testing/containerFixture";
import { appHref, appKey, findApp, groupApps } from "./appKey";

describe("appKey", () => {
  test.each(cases)("$why", ({ key, container }) => {
    expect(appKey({ labels: {}, ...container } as Parameters<typeof appKey>[0])).toBe(key);
  });
});

const names: Record<string, string> = { h1: "homelab", h2: "nas" };
const hostName = (id: string) => names[id];
const compose = (id: string, host = "h1", state: ContainerState = "running", name = `shop-api-${id}`) =>
  containerFixture({
    id,
    name,
    host,
    state,
    labels: { "com.docker.compose.project": "shop", "com.docker.compose.service": "api" },
  });
const task = (id: string, state: ContainerState) =>
  containerFixture({
    id,
    name: `web.1.${id}`,
    host: "h1",
    state,
    labels: { "com.docker.swarm.service.name": "web" },
  });
const pod = (kind: string) =>
  containerFixture({
    id: `prod:web-${kind}:web`,
    name: `web-${kind}`,
    host: "h1",
    state: "running",
    labels: { "@k8s.namespace": "prod", "@k8s.workload.kind": kind, "@k8s.workload.name": "web" },
  });
const ids = (app?: { copies: { id: string }[] }) => app?.copies.map((c) => c.id);

describe("groupApps", () => {
  test("puts copies together and hosts apart", () => {
    const apps = groupApps([compose("1"), compose("2"), compose("3", "h2")], { hostName });
    expect(apps.map((a) => [a.path, ids(a)])).toEqual([
      ["homelab/shop/api", ["1", "2"]],
      ["nas/shop/api", ["3"]],
    ]);
  });

  test("uses the longer address for two hosts that share a name", () => {
    const same = () => "server";
    const apps = groupApps([compose("1"), compose("2", "h2")], { hostName: same });
    expect(apps.map((a) => a.path)).toEqual(["h1/shop/api", "h2/shop/api"]);
    expect(ids(findApp(apps, "h2/shop/api", same))).toEqual(["2"]);
    // A link from before the second host joined still opens something.
    expect(findApp(apps, "server/shop/api", same)).toBeDefined();
  });

  test("uses the longer address for two workloads that share a name", () => {
    expect(groupApps([pod("Deployment")], { hostName })[0].path).toBe("k8s/prod/web");
    expect(groupApps([pod("Deployment"), pod("CronJob")], { hostName }).map((a) => a.path)).toEqual([
      "k8s/prod/web~deployment",
      "k8s/prod/web~cronjob",
    ]);
  });

  test("counts one copy while an update swaps it", () => {
    const old = compose("old");
    const next = compose("new", "h1", "created", "0123456789ab_shop-api-1");
    expect(ids(groupApps([old, next], { hostName })[0])).toEqual(["old"]);
    expect(ids(groupApps([next], { hostName })[0])).toEqual(["new"]);
  });

  test("keeps a crashed compose copy, and leaves out the swarm tasks an update replaced", () => {
    expect(ids(groupApps([compose("1"), compose("2", "h1", "exited")], { hostName })[0])).toEqual(["1", "2"]);
    const tasks = [task("a", "exited"), task("b", "running")];
    expect(ids(groupApps(tasks, { hostName })[0])).toEqual(["b"]);
    expect(groupApps(tasks, { hostName })[0].all.map((c) => c.id)).toEqual(["a", "b"]);
    expect(ids(groupApps(tasks, { hostName, stopped: true })[0])).toEqual(["a", "b"]);
    expect(ids(groupApps([task("a", "exited")], { hostName })[0])).toEqual(["a"]);
  });

  test("between two runs of a crash loop, counts what each slot ran last", () => {
    const run = (id: string, start: number, name = "web.1", host = "h1", state: ContainerState = "exited") => {
      const labels = {
        "com.docker.swarm.service.id": "s",
        "com.docker.swarm.service.name": "web",
        "com.docker.swarm.task.id": id,
        "com.docker.swarm.task.name": `${name}.${id}`,
      };
      return containerFixture({ id, name: `${name}.${id}`, host, state, labels, created: new Date(start) });
    };
    // A slot's task can move to another node.
    const replicated = [run("a", 1), run("b", 3, "web.1", "h2"), run("c", 2), run("d", 1, "web.2")];
    expect(ids(groupApps(replicated, { hostName })[0])).toEqual(["b", "d"]);
    expect(groupApps(replicated, { hostName })[0].all).toHaveLength(4);
    // One on every node: they all have the service's name.
    const everywhere = [run("a", 1, "web"), run("b", 2, "web"), run("c", 1, "web", "h2")];
    expect(ids(groupApps(everywhere, { hostName })[0])).toEqual(["b", "c"]);
  });
});

test("appHref keeps the slashes and escapes the rest", () => {
  expect(appHref("my nas/shop/api")).toBe("/app/my%20nas/shop/api");
});
