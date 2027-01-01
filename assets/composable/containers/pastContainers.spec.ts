/**
 * @vitest-environment jsdom
 */
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { ref, type Ref } from "vue";
import EventSource from "@/testing/eventSourceMock";
import type { App } from "@/models/appKey";
import type { RemovedContainer } from "@/types/generated/container";
import type { CloudLogHit } from "@/composable/cloud/cloudLogSearch";
import { cursorAt, fetchStoredLines, storedLine } from "@/composable/cloud/removedContainerLogs";
import { partsOf, pastLog, usePastContainers } from "./pastContainers";

vi.mock("@/composable/cloud/removedContainerLogs", async (original) => ({
  ...(await original<object>()),
  fetchStoredLines: vi.fn(),
}));

const available = ref(false);
vi.mock("@/composable/cloud/cloudLogSearch", async (original) => ({
  ...(await original<object>()),
  useCloudSearchHandoff: () => ({ available }),
}));

const T0 = Date.UTC(2026, 9, 2);
const record = (id: string, name: string, end: number, extra = {}) =>
  ({
    id,
    name,
    host: "h1",
    image: "shop:1",
    finishedAt: new Date(T0 + end).toISOString(),
    removedAt: new Date(T0 + end).toISOString(),
    ...extra,
  }) as RemovedContainer;

describe("pastLog", () => {
  // Every line Cloud has, by container, 200 a page as the server gives them.
  let stored: Record<string, number[]>;
  beforeEach(() => {
    vi.mocked(fetchStoredLines).mockReset();
    vi.mocked(fetchStoredLines).mockImplementation(async (ids, { before, after } = {}) => {
      const lines = [ids]
        .flat()
        .flatMap((id) => stored[id].map((ms) => ({ id, ms })))
        .sort((a, b) => a.ms - b.ms);
      const ms = (cursor: string) => Number(BigInt(cursor) / 1_000_000n) - T0;
      const inWindow = after
        ? lines.filter((l) => l.ms >= ms(after))
        : lines.filter((l) => !before || l.ms < ms(before)).reverse();
      const page = inWindow.slice(0, 200);
      const last = page.at(-1);
      return {
        hits: page.map(({ id, ms }) => ({
          containerId: id,
          ts: (T0 + ms) * 1e6,
          message: `${id}${ms}`,
          logId: ms + 1,
        })),
        hasMore: inWindow.length > page.length,
        nextBefore: last && cursorAt(T0 + last.ms),
        nextAfter: last && cursorAt(T0 + last.ms + 1),
      } as Awaited<ReturnType<typeof fetchStoredLines>>;
    });
  });
  const span = (from: number, count: number, step: number) => Array.from({ length: count }, (_, i) => from + i * step);

  test("reads several containers back as one log, in order, with nothing missing or twice", async () => {
    stored = { a: span(0, 700, 10), b: span(5, 300, 30), c: span(9_000, 450, 1) };
    const next = pastLog(async () => [
      record("c", "c", 9_450),
      // Nothing saw this one end, so its record says nothing about its newest line.
      record("b", "b", 100, { fromCloud: true }),
      record("a", "a", 7_000),
    ]).backFrom();
    const all: string[] = [];
    for (let i = 0, more = true; more && i < 50; i++) {
      const page = await next();
      more = page.more;
      all.unshift(...page.lines.map((l) => l.message as string));
    }
    const wrote = Object.entries(stored).flatMap(([c, times]) => times.map((ms) => ({ ms, text: `${c}${ms}` })));
    expect(all).toHaveLength(wrote.length);
    expect(new Set(all)).toEqual(new Set(wrote.map((w) => w.text)));
    const times = all.map((t) => Number(t.slice(1)));
    expect(times).toEqual([...times].sort((x, y) => x - y));
  });

  // Replaced 450 times, each one starting before the last had ended.
  const many = Array.from({ length: 450 }, (_, i) => ({ id: `c${i}`, from: i * 101, end: i * 101 + 140 }));
  const replaced = async () => many.map((c) => record(c.id, "c", c.end)).reverse();

  test.each([1, 15])("reads back through more containers than Cloud takes at once, %i lines each", async (count) => {
    stored = Object.fromEntries(many.map((c) => [c.id, span(c.from, count, 10)]));
    for (const at of [undefined, 30_000]) {
      const next = pastLog(replaced).backFrom(at === undefined ? undefined : new Date(T0 + at));
      const all: string[] = [];
      for (let i = 0, more = true; more && i < 200; i++) {
        const page = await next();
        more = page.more;
        all.unshift(...page.lines.map((l) => l.message as string));
      }
      const wrote = many.flatMap((c) => stored[c.id].filter((ms) => ms < (at ?? Infinity)).map((ms) => `${c.id}${ms}`));
      expect(all).toHaveLength(wrote.length);
      expect(new Set(all)).toEqual(new Set(wrote));
    }
    expect(Math.max(...vi.mocked(fetchStoredLines).mock.calls.map(([ids]) => [ids].flat().length))).toBe(200);
  });

  test.each([1, 15])("reads on through more containers than Cloud takes at once, %i lines each", async (count) => {
    stored = Object.fromEntries(many.map((c) => [c.id, span(c.from, count, 10)]));
    const { onFrom } = pastLog(replaced);
    const all = new Set<string>();
    let from: number | undefined = 1_000;
    for (let i = 0; from !== undefined && i < 200; i++) {
      const page = await onFrom(new Date(T0 + from));
      for (const l of page.lines) all.add(l.message as string);
      const end = page.end === undefined ? undefined : page.end - T0;
      from = end === from ? end! + 1 : end;
    }
    expect(from).toBeUndefined();
    expect(all).toEqual(
      new Set(many.flatMap((c) => stored[c.id].filter((ms) => ms >= 1_000).map((ms) => `${c.id}${ms}`))),
    );
  });

  test("a failed page can be asked for again", async () => {
    stored = { a: span(0, 3, 1) };
    const next = pastLog(async () => [record("a", "a", 10)]).backFrom();
    vi.mocked(fetchStoredLines).mockRejectedValueOnce(new Error("502"));
    await expect(next()).rejects.toThrow();
    expect((await next()).lines).toHaveLength(3);
  });
});

// Nanoseconds are past what a number holds: this one divides to a hair under its millisecond.
test("a stored line keeps the time the stream gave it", () => {
  const ms = 1796600000042;
  expect(storedLine({ containerId: "a", ts: ms * 1e6, message: "x" } as CloudLogHit).date.getTime()).toBe(ms);
});

describe("pastLog, reading on", () => {
  const line = (containerId: string, ms: number, level: string) => ({
    containerId,
    ts: (T0 + ms) * 1e6,
    message: `${containerId}${ms}`,
    logId: ms + 1,
    level,
  });
  type Page = Awaited<ReturnType<typeof fetchStoredLines>>;
  beforeEach(() => vi.mocked(fetchStoredLines).mockReset());

  test("keeps what it already read when the next page fails", async () => {
    vi.mocked(fetchStoredLines)
      .mockResolvedValueOnce({
        hits: [line("b", 105, "info"), line("b", 104, "info")],
        hasMore: true,
        nextBefore: "1",
      } as Page)
      .mockRejectedValueOnce(new Error("502"))
      .mockResolvedValueOnce({
        hits: [line("b", 105, "info"), line("b", 104, "info")],
        hasMore: true,
        nextBefore: "1",
      } as Page)
      .mockResolvedValueOnce({ hits: [line("a", 1, "info")] } as Page);
    const next = pastLog(async () => [record("b", "b", 110), record("a", "a", 10)]).backFrom();
    await expect(next()).rejects.toThrow();
    expect((await next()).lines.map((l) => l.message)).toEqual(["a1", "b104", "b105"]);
  });

  test("reads on from a moment, saying how far a page that has more after it goes", async () => {
    const { onFrom } = pastLog(
      async () => [record("b", "b", 5_000), record("a", "a", 10)],
      (l) => l.level === "error",
    );
    vi.mocked(fetchStoredLines).mockResolvedValueOnce({
      hits: [line("b", 1_000, "error"), line("b", 1_200, "info")],
      hasMore: true,
    } as Page);
    const page = await onFrom(new Date(T0 + 500));
    // The one that had ended by then is not asked for, and the end counts the lines filtered out.
    expect(fetchStoredLines).toHaveBeenCalledWith(["b"], { after: cursorAt(T0 + 500) });
    expect(page.lines.map((l) => l.message)).toEqual(["b1000"]);
    expect(page.end).toBe(T0 + 1_200);
    expect(await onFrom(new Date(T0 + 6_000))).toEqual({ lines: [] });
  });

  test("reads on past pages the filter hides", async () => {
    const { onFrom } = pastLog(
      async () => [record("b", "b", 5_000)],
      (l) => l.level === "error",
    );
    vi.mocked(fetchStoredLines)
      .mockResolvedValueOnce({ hits: [line("b", 1_000, "info")], hasMore: true, nextAfter: "7" } as Page)
      .mockResolvedValueOnce({ hits: [line("b", 2_000, "error")] } as Page);
    const page = await onFrom(new Date(T0 + 500));
    expect(fetchStoredLines).toHaveBeenLastCalledWith(["b"], { after: "7" });
    expect(page.lines.map((l) => l.message)).toEqual(["b2000"]);
    expect(page.end).toBeUndefined();
  });

  test("lines of one millisecond keep the order they were written in", async () => {
    const at = (ms: number, message: string) => ({ ...line("a", ms, "error"), message });
    vi.mocked(fetchStoredLines).mockResolvedValueOnce({
      hits: [at(6, "after"), at(5, "  at two"), at(5, "  at one"), at(5, "Error")],
    } as Page);
    const page = await pastLog(async () => [record("a", "a", 10)]).backFrom()();
    expect(page.lines.map((l) => l.message)).toEqual(["Error", "  at one", "  at two", "after"]);
  });

  test("a filter that matches nothing stops instead of reading everything", async () => {
    let at = 1_000_000;
    vi.mocked(fetchStoredLines).mockImplementation(
      async () =>
        ({ hits: Array.from({ length: 200 }, () => line("a", at--, "info")), hasMore: true, nextBefore: "1" }) as Page,
    );
    const next = pastLog(
      async () => [record("a", "a", 1_000_001)],
      (l) => l.level === "error",
    ).backFrom();
    let calls = 0;
    let page = await next();
    for (; page.more && calls < 100; calls++) page = await next();
    expect(page.stopped).toBe(true);
    expect(calls).toBeLessThan(10);
    expect(vi.mocked(fetchStoredLines).mock.calls.length).toBeLessThan(40);
  });
});

describe("usePastContainers", () => {
  beforeEach(() => setActivePinia(createPinia()));
  afterEach(() => vi.unstubAllGlobals());

  test("takes the app's own names on its own host, whatever an update renamed them to", () => {
    vi.stubGlobal("EventSource", EventSource);
    const store = useContainerStore();
    store.rememberRemoved([
      record("1", "shop-api-1", 1),
      record("2", "0123456789ab_shop-api-1", 2),
      record("3", "shop-worker-1", 3),
      record("4", "shop-api-1", 4, { host: "h2" }),
      record("live", "shop-api-1", 5),
    ]);
    const app = (key: string, name: string) =>
      ref({ key, all: [{ id: "live", name, host: "h1" }] }) as unknown as Ref<App>;
    expect(usePastContainers(app("h1/shop/api", "shop-api-1")).past.value.map((r) => r.id)).toEqual(["2", "1"]);

    store.rememberRemoved([record("5", `web.1.${"a".repeat(25)}`, 6, { host: "h2" })]);
    expect(usePastContainers(app("swarm/web", "web.1")).past.value.map((r) => r.id)).toEqual(["5"]);

    // A global service has the node's id where the slot would be, and all its copies go by the service's name.
    store.rememberRemoved([record("6", `agent.${"n".repeat(25)}.${"t".repeat(25)}`, 7, { host: "h2" })]);
    expect(usePastContainers(app("swarm/agent", "agent")).past.value.map((r) => r.id)).toEqual(["6"]);
  });

  describe("of a group", () => {
    const part = (key: string, host: string, name: string) => ({
      key,
      name,
      all: [{ id: `${key}-live`, name, host }],
      copies: [],
    });
    const group = (apps: ReturnType<typeof part>[], hosts?: string[]) =>
      ({
        key: "/host/h1",
        all: apps.flatMap((a) => a.all),
        group: { apps, hosts: hosts && new Set(hosts) },
      }) as unknown as App;

    test("takes what ran each of its apps, on its own hosts", () => {
      vi.stubGlobal("EventSource", EventSource);
      const task = (n: string) => `web.1.${n.repeat(25)}`;
      const store = useContainerStore();
      store.rememberRemoved([
        record("1", "db", 1),
        record("2", "db", 2, { host: "h2" }),
        record("3", task("a"), 3, { host: "h2" }),
        record("4", task("b"), 4),
        record("5", "other", 5),
      ]);
      const apps = [part("h1/db", "h1", "db"), part("swarm/web", "h1", "web.1")];
      const ids = (app: App) => usePastContainers(ref(app) as Ref<App>).past.value.map((r) => r.id);
      expect(ids(group(apps))).toEqual(["4", "3", "1"]);
      expect(ids(group(apps, ["h1"]))).toEqual(["4", "1"]);

      const host = group(apps, ["h1"]);
      const parts = partsOf(host, usePastContainers(ref(host) as Ref<App>).past.value);
      expect(parts.map((p) => [p.app.key, p.past.map((r) => r.id)])).toEqual([
        ["h1/db", ["1"]],
        ["swarm/web", ["4"]],
      ]);
    });

    test("asks Cloud once for many names", async () => {
      vi.stubGlobal("EventSource", EventSource);
      available.value = true;
      const asked = vi.spyOn(useContainerStore(), "askRemoved").mockResolvedValue();
      const named = (n: number) => Array.from({ length: n }, (_, i) => part(`h1/${i}`, "h1", `c${i}`));
      await usePastContainers(ref(group(named(3))) as Ref<App>).load();
      expect(asked.mock.calls.map(([name]) => name)).toEqual(["c0", "c1", "c2"]);
      asked.mockClear();
      await usePastContainers(ref(group(named(40))) as Ref<App>).load();
      expect(asked.mock.calls.map(([name]) => name)).toEqual([""]);
    });
  });
});
