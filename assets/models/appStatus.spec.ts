/**
 * @vitest-environment jsdom
 */
import { describe, expect, test, vi } from "vitest";
import { appLabel, appStatus, troubleOf } from "./appStatus";
import { groupApps } from "./appKey";
import { containerFixture } from "@/testing/containerFixture";
import type { ContainerInit } from "./Container";

vi.mock("@/stores/config", () => ({ __esModule: true, default: { base: "", hosts: [] }, withBase: (p: string) => p }));

describe("troubleOf", () => {
  test.each<[Partial<ContainerInit>, string | undefined]>([
    [{ state: "exited", exitCode: 0 }, undefined],
    [{ state: "exited" }, undefined],
    [{ state: "exited", exitCode: 1 }, "failed"],
    [{ state: "dead", exitCode: 139 }, "failed"],
    [{ state: "exited", exitCode: 130 }, undefined],
    [{ state: "exited", exitCode: 137 }, undefined],
    [{ state: "exited", exitCode: 143 }, undefined],
    [{ state: "running", exitCode: 1 }, undefined],
    [{ state: "restarting", exitCode: 1 }, "restarting"],
    [{ state: "running", health: "unhealthy" }, "unhealthy"],
    [{ state: "running", health: "starting" }, undefined],
    [{ state: "exited", health: "unhealthy" }, undefined],
  ])("%o -> %s", (init, expected) => expect(troubleOf(containerFixture(init))).toBe(expected));
});

test("appLabel keeps the name of a container an update is moving aside", () => {
  const [app] = groupApps([containerFixture({ name: "redis-dozzle-old-d7d2da00c03a" })], { hostName: () => "host" });
  expect(appLabel(app)).toBe("redis");
});

describe("appStatus", () => {
  const at = (minute: number) => new Date(Date.UTC(2026, 0, 1, 0, minute));
  const app = (labels: Record<string, string>, copies: Partial<ContainerInit>[]) =>
    groupApps(
      copies.map((init, i) => containerFixture({ id: `c${i}`, name: `web-${i}`, labels, created: at(i), ...init })),
      { hostName: () => "host", stopped: true },
    )[0];
  const compose = { "com.docker.compose.project": "shop", "com.docker.compose.service": "web" };
  const swarm = {
    "com.docker.swarm.service.name": "web",
    "com.docker.swarm.service.id": "s",
    "com.docker.swarm.task.name": "web.1.x",
    "com.docker.swarm.task.id": "x",
  };

  test("a copy in trouble speaks for the app, and the ones like it are counted", () => {
    const status = appStatus(app(compose, [{ health: "unhealthy" }, {}, { health: "unhealthy" }]));
    expect(status).toMatchObject({ trouble: "unhealthy", count: 2 });
    expect(status.lead.health).toBe("unhealthy");
  });

  test("a running copy speaks for the app before a stopped one", () => {
    const status = appStatus(app(compose, [{ startedAt: at(1) }, { state: "exited", exitCode: 0, finishedAt: at(9) }]));
    expect(status).toMatchObject({ lead: { id: "c0" }, trouble: undefined, count: 0 });
  });

  test("a stopped copy of a compose service is marked while the others run", () => {
    expect(appStatus(app(compose, [{}, { state: "exited", exitCode: 1 }]))).toMatchObject({
      trouble: "failed",
      count: 1,
    });
  });

  test("a task swarm replaced does not mark a service that runs", () => {
    expect(appStatus(app(swarm, [{ state: "exited", exitCode: 1 }, {}])).trouble).toBeUndefined();
  });

  test("with no task running, only how the newest one ended counts", () => {
    const [failed, stopped] = [
      { state: "exited", exitCode: 1 },
      { state: "exited", exitCode: 143 },
    ] as const;
    expect(appStatus(app(swarm, [failed, stopped])).trouble).toBeUndefined();
    expect(appStatus(app(swarm, [stopped, failed]))).toMatchObject({ trouble: "failed", count: 1 });
  });
});
