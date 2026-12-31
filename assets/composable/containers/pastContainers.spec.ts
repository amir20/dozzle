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
import { fetchStoredLines, storedLine } from "@/composable/cloud/removedContainerLogs";
import { pastLogReader, usePastContainers } from "./pastContainers";

vi.mock("@/composable/cloud/removedContainerLogs", async (original) => ({
  ...(await original<object>()),
  fetchStoredLines: vi.fn(),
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

describe("pastLogReader", () => {
  // Every line Cloud has, by container, 200 a page as the server gives them.
  let stored: Record<string, number[]>;
  beforeEach(() => {
    vi.mocked(fetchStoredLines).mockReset();
    vi.mocked(fetchStoredLines).mockImplementation(async (containerId, before) => {
      const older = stored[containerId].filter((ms) => !before || ms < Number(before)).sort((a, b) => b - a);
      const page = older.slice(0, 200);
      return {
        hits: page.map((ms) => ({
          containerId,
          ts: (T0 + ms) * 1e6,
          message: `${containerId}${ms}`,
          logId: ms + 1,
        })),
        hasMore: older.length > page.length,
        nextBefore: String(page.at(-1)),
      } as Awaited<ReturnType<typeof fetchStoredLines>>;
    });
  });
  const span = (from: number, count: number, step: number) => Array.from({ length: count }, (_, i) => from + i * step);

  test("reads several containers back as one log, in order, with nothing missing or twice", async () => {
    stored = { a: span(0, 700, 10), b: span(5, 300, 30), c: span(7_000, 450, 1) };
    const next = pastLogReader(async () => [
      record("c", "c", 7_450),
      // Nothing saw this one end, so its record says nothing about its newest line.
      record("b", "b", 100, { fromCloud: true }),
      record("a", "a", 7_000),
    ]);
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

  test("does not ask for a container that ended before what is being read", async () => {
    stored = { a: span(0, 10, 1), b: span(1_000, 400, 1) };
    const next = pastLogReader(async () => [record("b", "b", 1_400), record("a", "a", 10)]);
    expect((await next()).lines).toHaveLength(200);
    expect(vi.mocked(fetchStoredLines).mock.calls.map(([id]) => id)).toEqual(["b"]);
  });

  test("asks several containers at once when each has only a few lines", async () => {
    const ids = [..."gfedcba"];
    stored = Object.fromEntries(ids.map((id, i) => [id, [1_000 - i * 100]]));
    let open = 0;
    let most = 0;
    const answer = vi.mocked(fetchStoredLines).getMockImplementation()!;
    vi.mocked(fetchStoredLines).mockImplementation(async (...args) => {
      most = Math.max(most, ++open);
      await Promise.resolve();
      open--;
      return answer(...args);
    });
    const page = await pastLogReader(async () => ids.map((id, i) => record(id, id, 1_000 - i * 100)))();
    expect(page.lines.map((l) => l.containerID).join("")).toBe("abcdefg");
    expect(most).toBe(4);
  });

  test("a failed page can be asked for again", async () => {
    stored = { a: span(0, 3, 1) };
    const next = pastLogReader(async () => [record("a", "a", 10)]);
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

describe("pastLogReader, reading on", () => {
  const line = (containerId: string, ms: number, level: string) => ({
    containerId,
    ts: (T0 + ms) * 1e6,
    message: `${containerId}${ms}`,
    logId: ms + 1,
    level,
  });
  type Page = Awaited<ReturnType<typeof fetchStoredLines>>;
  beforeEach(() => vi.mocked(fetchStoredLines).mockReset());

  test("keeps what it already read when the next container's page fails", async () => {
    vi.mocked(fetchStoredLines)
      .mockResolvedValueOnce({ hits: [line("b", 105, "info"), line("b", 104, "info")] } as Page)
      .mockRejectedValueOnce(new Error("502"))
      .mockResolvedValueOnce({ hits: [line("a", 1, "info")] } as Page);
    const next = pastLogReader(async () => [record("b", "b", 110), record("a", "a", 10)]);
    await expect(next()).rejects.toThrow();
    expect((await next()).lines.map((l) => l.message)).toEqual(["a1", "b104", "b105"]);
  });

  test("lines of one millisecond keep the order they were written in", async () => {
    const at = (ms: number, message: string) => ({ ...line("a", ms, "error"), message });
    vi.mocked(fetchStoredLines).mockResolvedValueOnce({
      hits: [at(6, "after"), at(5, "  at two"), at(5, "  at one"), at(5, "Error")],
    } as Page);
    const page = await pastLogReader(async () => [record("a", "a", 10)])();
    expect(page.lines.map((l) => l.message)).toEqual(["Error", "  at one", "  at two", "after"]);
  });

  test("a filter that matches nothing stops instead of reading everything", async () => {
    let at = 1_000_000;
    vi.mocked(fetchStoredLines).mockImplementation(
      async () =>
        ({ hits: Array.from({ length: 200 }, () => line("a", at--, "info")), hasMore: true, nextBefore: "1" }) as Page,
    );
    const next = pastLogReader(
      async () => [record("a", "a", 1_000_001)],
      (l) => l.level === "error",
    );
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
  });
});
