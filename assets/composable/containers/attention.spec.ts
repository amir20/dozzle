/**
 * @vitest-environment jsdom
 */
import { describe, expect, test, vi } from "vitest";
import { groupApps } from "@/models/appKey";
import type { ContainerInit } from "@/models/Container";
import type { Host } from "@/stores/hosts";
import { containerFixture } from "@/testing/containerFixture";
import { attention } from "./attention";

vi.mock("@/stores/config", () => ({ __esModule: true, default: { base: "", hosts: [] }, withBase: (p: string) => p }));

const now = Date.UTC(2026, 0, 10);
const daysAgo = (days: number) => new Date(now - days * 24 * 60 * 60 * 1000);
const apps = (...containers: Partial<ContainerInit>[]) =>
  groupApps(
    containers.map((init) => containerFixture({ id: init.name, startedAt: daysAgo(9), ...init })),
    { hostName: () => "host", stopped: true },
  );
const host = (init: Partial<Host>) => ({ id: "h", name: "paris", available: true, ...init }) as Host;
const keys = (items: ReturnType<typeof attention>) => items.map(({ key }) => key);

describe("attention", () => {
  test("lists the apps in trouble, the latest to change first", () => {
    const items = attention(
      apps(
        { name: "web" },
        { name: "api", health: "unhealthy" },
        { name: "backup", state: "exited", exitCode: 1, finishedAt: daysAgo(1) },
        { name: "job", state: "exited", exitCode: 0, finishedAt: daysAgo(1) },
      ),
      [],
      now,
    );
    expect(keys(items)).toEqual(["localhost/backup", "localhost/api"]);
  });

  test("lets go of a container that failed long ago, but not of one that is still unhealthy", () => {
    const items = attention(
      apps(
        { name: "old", state: "exited", exitCode: 1, finishedAt: daysAgo(8) },
        { name: "api", health: "unhealthy", startedAt: daysAgo(80) },
      ),
      [],
      now,
    );
    expect(keys(items)).toEqual(["localhost/api"]);
  });

  test("a pod that keeps crashing shows beside copies that run, without asking for stopped ones", () => {
    const pod = (id: string, state: ContainerInit["state"]) =>
      containerFixture({
        id: `prod:${id}:web`,
        name: id,
        state,
        labels: { "@k8s.namespace": "prod", "@k8s.workload.kind": "Deployment", "@k8s.workload.name": "web" },
      });
    const grouped = groupApps(
      [pod("a", "running"), pod("b", "running"), pod("c", "restarting"), pod("old", "exited")],
      {
        hostName: () => "host",
      },
    );
    expect(grouped[0].copies.map((c) => c.name)).toEqual(["a", "b", "c"]);
    expect(attention(grouped, [], now)).toMatchObject([{ trouble: "restarting", count: 1 }]);
  });

  test("a copy that failed long ago does not hide one that is unhealthy now", () => {
    const labels = { "com.docker.compose.project": "shop", "com.docker.compose.service": "api" };
    const items = attention(
      apps(
        { name: "api-1", labels, health: "unhealthy", startedAt: daysAgo(30) },
        { name: "api-2", labels, state: "exited", exitCode: 1, finishedAt: daysAgo(8) },
      ),
      [],
      now,
    );
    expect(items).toMatchObject([{ trouble: "unhealthy" }]);
  });

  test("an app in a crash loop stays while it runs between two crashes, until it has been up for a minute", () => {
    const at = (seconds: number, init: Partial<ContainerInit>) =>
      attention(apps({ name: "relay", startedAt: new Date(now), ...init }), [], now + seconds * 1000);
    expect(at(1, { state: "running" })).toEqual([]);
    expect(at(2, { state: "restarting" })).toMatchObject([{ trouble: "restarting" }]);
    expect(at(3, { state: "running" })).toMatchObject([{ trouble: "restarting" }]);
    expect(at(61, { state: "running" })).toEqual([]);
    expect(at(62, { state: "running" })).toEqual([]);
  });

  test("two apps in a crash loop keep their order whichever crashed last", () => {
    const loop = (a: number, b: number) =>
      attention(
        apps(
          { name: "b", state: "restarting", finishedAt: daysAgo(b) },
          { name: "a", state: "restarting", finishedAt: daysAgo(a) },
        ),
        [],
        now,
      );
    expect(keys(loop(1, 2))).toEqual(["localhost/a", "localhost/b"]);
    expect(keys(loop(2, 1))).toEqual(["localhost/a", "localhost/b"]);
  });

  test("lists a disk that is nearly full, by its drive's name when there are several", () => {
    const full = { total: 100, free: 7 };
    const items = attention(
      [],
      [
        host({ id: "one", diskTotal: 100, diskFree: 7 }),
        host({ id: "two", diskTotal: 100, diskFree: 50, disks: [{ name: "media", ...full }] }),
        host({ id: "roomy", diskTotal: 100, diskFree: 10 }),
        host({ id: "gone", diskTotal: 100, diskFree: 1, available: false }),
      ],
    );
    expect(items).toMatchObject([
      { key: "disk/one/Docker", percent: 93, drive: undefined },
      { key: "disk/two/media", percent: 93, drive: "media" },
    ]);
  });
});
