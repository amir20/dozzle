/**
 * @vitest-environment jsdom
 */
import { describe, expect, test } from "vitest";
import { DeployLogEntry, ReplacedLogEntry, SimpleLogEntry, type LogEntry, type LogMessage } from "@/models/LogEntry";
import type { ContainerUpdate } from "@/models/ContainerUpdate";
import type { Container } from "@/models/Container";
import type { App } from "@/models/appKey";
import type { RemovedContainer } from "@/types/generated/container";
import { partsOf } from "@/composable/containers/pastContainers";
import { deployMarks, markReplaced } from "./replacedContainers";

// Times are seconds; `end` makes it a stopped one.
const container = (id: string, start: number, image = "shop:1", end?: number, labels = {}) =>
  ({
    id,
    name: `${id}-1`,
    created: new Date(start * 1000),
    startedAt: new Date(start * 1000),
    finishedAt: new Date((end ?? 0) * 1000),
    state: end ? "exited" : "running",
    image,
    labels,
  }) as unknown as Container;
const removed = (id: string, end: number, image: string, extra = {}) =>
  ({
    id,
    name: `${id}-1`,
    image,
    finishedAt: new Date(end * 1000).toISOString(),
    removedAt: "",
    ...extra,
  }) as RemovedContainer;
const line = (id: string, s: number) =>
  new SimpleLogEntry(`${id}@${s}`, id, s, new Date(s * 1000), "info", "stdout", "");
const app = (copies: Container[], past: Container[]) => ({ copies, all: [...past, ...copies] }) as App;
const show = (list: LogEntry<LogMessage>[]) =>
  list.map((m) => (m instanceof ReplacedLogEntry ? `${m.before.id}:${m.from}>${m.to}` : m.message));

describe("markReplaced", () => {
  const one = container("a", 1, "shop:1", 20);
  const two = container("b", 20, "shop:2", 40);
  const three = container("c", 40, "shop:2");

  test("marks each change of container, with the versions", () => {
    const lines = [line("a", 2), line("a", 3), line("b", 21), line("b", 22), line("c", 41)];
    const rows = markReplaced(lines, app([three], [one, two]));
    expect(show(rows)).toEqual(["a@2", "a@3", "a:1>2", "b@21", "b@22", "b:2>2", "c@41"]);
    expect(new Set(rows.map((r) => r.id)).size).toBe(rows.length);
  });

  test("marks nothing until lines of the old container are above", () => {
    const lines = [line("b", 21), line("b", 22)];
    expect(show(markReplaced(lines, app([two], [one])))).toEqual(["b@21", "b@22"]);
  });

  test("copies running side by side are not replacements of each other", () => {
    const lines = [line("a", 2), line("b", 21), line("a", 22)];
    expect(markReplaced(lines, app([one, two], []))).toBe(lines);
  });

  test("an update of several copies gets one row, and the old copies none between them", () => {
    const old = [container("a1", 1, "shop:1", 50), container("a2", 2, "shop:1", 53)];
    const now = [container("b1", 50, "shop:2"), container("b2", 53, "shop:2")];
    const lines = [line("a1", 10), line("a2", 11), line("a1", 12), line("b1", 60), line("b2", 61)];
    expect(show(markReplaced(lines, app(now, old)))).toEqual(["a1@10", "a2@11", "a1@12", "a2:1>2", "b1@60", "b2@61"]);
  });

  test("a rollout that starts the new pod first is marked, on the same tag too", () => {
    const old = container("a", 1, "shop:latest", 24, { "pod-template-hash": "x" });
    const now = container("b", 20, "shop:latest", undefined, { "pod-template-hash": "y" });
    const lines = [line("a", 19), line("b", 21), line("a", 22), line("b", 23)];
    expect(show(markReplaced(lines, app([now], [old])))).toEqual(["a@19", "a:latest>latest", "b@21", "a@22", "b@23"]);
  });

  test("names versions only when they tell the two apart", () => {
    const digest = (c: string) => `@sha256:${c.repeat(64)}`;
    const between = (from: string, to: string) =>
      show(
        markReplaced([line("a", 2), line("b", 21)], app([container("b", 20, to)], [container("a", 1, from, 20)])),
      )[1];
    expect(between("shop:main", `shop:main${digest("a")}`)).toBe("a:main>main");
    expect(between(`shop:main${digest("a")}`, `shop:main${digest("b")}`)).toBe(
      "a:main (aaaaaaaaaaaa)>main (bbbbbbbbbbbb)",
    );
    expect(between("bfd1b6bbc3d9", "shop:main")).toBe("a:>");
  });

  test("goes on through containers that are gone, with how each ended", () => {
    const gone = [removed("y", 20, "shop:0.2", { exitCode: 1 }), removed("x", 10, "shop:0.1", { oomKilled: true })];
    const now = container("a", 20, "shop:1");
    const rows = markReplaced([line("x", 5), line("y", 11), line("a", 21)], app([now], []), gone);
    expect(show(rows)).toEqual(["x@5", "x:0.1>0.2", "y@11", "y:0.2>1", "a@21"]);
    expect((rows[1] as ReplacedLogEntry).before.removed?.oomKilled).toBe(true);
    expect((rows[3] as ReplacedLogEntry).before.removed?.exitCode).toBe(1);
  });

  test("marks one of the same name and tag that nothing saw end", () => {
    const task = (id: string) => `web.1.${id.repeat(25)}`;
    const gone = ["y", "x"].map((id) => removed(id, 0, "shop:1", { name: task(id), fromCloud: true }));
    const now = { ...container("a", 40, "shop:1"), name: "web.1" } as Container;
    const rows = markReplaced([line("x", 5), line("y", 21), line("a", 41)], app([now], []), gone);
    expect(show(rows)).toEqual(["x@5", "x:1>1", "y@21", "y:1>1", "a@41"]);
  });

  test("copies that a label gives one name are still not replacements of each other", () => {
    const named = (c: Container) => ({ ...c, name: "shop" }) as Container;
    const old = [container("a1", 1, "shop:1", 50), container("a2", 2, "shop:1", 53)].map(named);
    const now = [container("b1", 50, "shop:2"), container("b2", 53, "shop:2")].map(named);
    const lines = [line("a1", 10), line("a2", 11), line("b1", 60)];
    expect(show(markReplaced(lines, app(now, old)))).toEqual(["a1@10", "a2@11", "a2:1>2", "b1@60"]);
    const gone = ["a2", "a1"].map((id) => removed(id, 0, "shop:1", { name: "shop", fromCloud: true }));
    expect(show(markReplaced(lines, app(now, []), gone))).toEqual(["a1@10", "a2@11", "a2:1>2", "b1@60"]);
  });

  test("leaves it to the update marker when there is one", () => {
    const marker = new DeployLogEntry({ newId: "b" } as ContainerUpdate, new Date(20_000));
    const lines = [line("a", 2), marker, line("b", 21)];
    expect(markReplaced(lines, app([two], [one]))).toEqual(lines);
  });
});

test("in a group, a container takes over only from one of its own app", () => {
  const web = { ...app([container("a", 20, "web:2")], [container("a0", 1, "web:1", 19)]), key: "h/web" };
  const db = { ...app([container("b", 10, "db:1")], []), key: "h/db" };
  const host = { ...app([...web.copies, ...db.copies], web.all), group: { apps: [web, db] } } as unknown as App;
  const lines = [line("a0", 2), line("b", 11), line("a", 21), line("b", 22)];
  const marked = partsOf(host, []).reduce(
    (rows, part) => markReplaced(rows, part.app, part.past),
    lines as LogEntry<LogMessage>[],
  );
  expect(show(marked)).toEqual(["a0@2", "b@11", "a0:1>2", "a@21", "b@22"]);
  expect(
    partsOf(host, [])
      .flatMap((part) => deployMarks(part.app, part.past))
      .map((m) => m.at),
  ).toEqual([20_000]);
});

describe("deployMarks", () => {
  const minutes = (n: number) => n * 60;

  test("an update of several copies is one mark, and one long after is another", () => {
    const old = [container("a1", 1, "shop:1", minutes(100)), container("a2", 1, "shop:1", minutes(101))];
    const now = [container("b1", minutes(100), "shop:2"), container("b2", minutes(101), "shop:2")];
    const gone = [removed("x", minutes(20), "shop:0")];
    const first = container("a0", minutes(20), "shop:1", minutes(50));
    expect(deployMarks(app(now, [...old, first]), gone)).toEqual([
      { at: minutes(20) * 1000, from: "0", to: "1" },
      { at: minutes(100) * 1000, from: "1", to: "2" },
    ]);
  });

  test("marks every deploy of containers that are gone, at the time Cloud first heard each", () => {
    const task = (id: string) => `web.1.${id.repeat(25)}`;
    // Nothing saw them end, and the tag never changed: only their name and start tell.
    const gone = ["d", "c", "b"].map((id) => removed(id, 0, "shop:1", { name: task(id), fromCloud: true }));
    const now = { ...container("e", minutes(900), "shop:1"), name: "web.1" } as Container;
    const starts = new Map([
      ["b", minutes(10) * 1000],
      ["c", minutes(300) * 1000],
      ["d", minutes(302) * 1000],
      ["e", minutes(901) * 1000],
    ]);
    expect(deployMarks(app([now], []), gone, starts).map((m) => m.at / 60_000)).toEqual([300, 302, 900]);
  });

  test("many deploys of several copies are one mark each", () => {
    const at = (deploy: number, copy: number) => minutes(deploy * 60) + copy * 20;
    const all = Array.from({ length: 12 }, (_, d) =>
      [0, 1, 2].map((copy) => ({ id: `d${d}c${copy}`, d, copy })),
    ).flat();
    const name = (copy: number) => `web.${copy + 1}`;
    const gone = all
      .filter(({ d }) => d < 11)
      .map(({ id, copy }) =>
        removed(id, 0, "shop:1", { name: `${name(copy)}.${id.padEnd(25, "x").slice(0, 25)}`, fromCloud: true }),
      );
    const now = all
      .filter(({ d }) => d === 11)
      .map(({ id, d, copy }) => ({ ...container(id, at(d, copy)), name: name(copy) }) as Container);
    const starts = new Map(all.map(({ id, d, copy }) => [id, at(d, copy) * 1000]));
    expect(deployMarks(app(now, []), gone, starts).map((m) => m.at / 3_600_000)).toEqual([
      1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11,
    ]);
  });

  test("updates of a Swarm service within minutes of each other are one mark each", () => {
    // Three slots, updated one after another every 6 seconds, by three updates 30 seconds apart.
    const task = (update: number, slot: number) => {
      const start = update * 30 + slot * 6;
      const end = update < 2 ? start + 30 : undefined;
      return { ...container(`u${update}s${slot}`, start, `shop:${update}`, end), name: `web.${slot}` } as Container;
    };
    const run = (update: number) => [0, 1, 2].map((slot) => task(update, slot));
    const service = { ...app(run(2), [...run(0), ...run(1)]), key: "swarm/shop/web" };
    const marks = [
      { at: 30_000, from: "0", to: "1" },
      { at: 60_000, from: "1", to: "2" },
    ];
    expect(deployMarks(service, [])).toEqual(marks);

    // The same once Docker removed the first ones.
    const gone = run(0).map((c) =>
      removed(c.id, +c.finishedAt / 1000, "shop:0", {
        name: `${c.name}.${c.id.padEnd(25, "x")}`,
        created: c.created.toISOString(),
      }),
    );
    expect(deployMarks({ ...service, all: [...run(1), ...run(2)] }, gone)).toEqual(marks);
  });

  test("a copy added while nothing went away is no update", () => {
    expect(deployMarks(app([container("a", 1), container("b", minutes(60))], []), [])).toEqual([]);
  });
});
