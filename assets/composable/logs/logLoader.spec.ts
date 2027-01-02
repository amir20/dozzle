/**
 * @vitest-environment jsdom
 */
import { describe, expect, test, vi } from "vitest";
import { ref, shallowRef, type Ref } from "vue";
import {
  DeployLogEntry,
  LoadMoreLogEntry,
  SimpleLogEntry,
  SkippedLogsEntry,
  type LogEntry,
  type LogMessage,
} from "@/models/LogEntry";
import type { ContainerUpdate } from "@/models/ContainerUpdate";
import type { Container } from "@/models/Container";
import { loadBetween } from "./loadBetween";
import { mergeByTime, olderCursor, reachedStartIn, useLogLoader } from "./logLoader";

vi.mock("./loadBetween", () => ({
  loadBetween: vi.fn(async () => ({ logs: [], signal: new AbortController().signal })),
}));

vi.mock("@/composable/cloud/alertMerger", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/composable/cloud/alertMerger")>()),
  useAlertMerger: () => ({
    withAlerts: async (logs: unknown[]) => logs,
    decorateVisible: () => {},
    forgetTrimmed: () => {},
  }),
}));

const T0 = Date.UTC(2026, 9, 2, 3, 0, 0);
const DAY = 24 * 3600_000;
const line = (ms: number) => new SimpleLogEntry("l", "a", ms, new Date(T0 + ms), "info", "stdout", "l");

describe("loadOlderLogs", () => {
  // The review's repro: a marker dated at yesterday's start above today's lines
  // used to be taken as the oldest line, so the load asked for lines from before
  // the container existed and scrolling up stopped loading.
  test("pages back from the oldest line, not from an update marker", async () => {
    const loader = new LoadMoreLogEntry(new Date(), async () => {});
    const marker = new DeployLogEntry({ newId: "a" } as ContainerUpdate, new Date(T0));
    const messages = shallowRef<LogEntry<LogMessage>[]>([loader, marker, line(DAY), line(DAY + 1_000)]);
    const loadedOlder = vi.fn();
    const { loadOlderLogs } = useLogLoader(
      messages,
      ref([{ id: "a", host: "h" } as Container]) as Ref<Container[]>,
      ref(new URLSearchParams()),
      ref(false),
      { loadedOlder },
    );

    expect(loader.wholeFrom?.()).toBe(DAY);
    await loadOlderLogs(loader);
    expect(loader.wholeFrom?.()).toBeUndefined();

    const [, , , to] = vi.mocked(loadBetween).mock.lastCall!;
    expect(to.getTime()).toBe(T0 + DAY);
    // Nothing older came back, so the container's start is reached.
    expect(loadedOlder).toHaveBeenCalledWith(new Set(["a"]));
  });
});

const of = (c: string, ms: number) => new SimpleLogEntry(`${c}${ms}`, c, ms, new Date(T0 + ms), "info", "stdout", "l");
const names = (logs: LogEntry<LogMessage>[]) => logs.map((l) => (l instanceof LoadMoreLogEntry ? "loader" : l.message));

describe("olderCursor", () => {
  const oldest = new Map([
    ["a", of("a", 5_000)],
    ["b", of("b", 1_000)],
    ["c", of("c", 9_000)],
  ]);

  test("is the latest oldest line among containers that have not reached their start", () => {
    expect(olderCursor(oldest, new Set())?.message).toBe("c9000");
    expect(olderCursor(oldest, new Set(["c"]))?.message).toBe("a5000");
  });

  test("is nothing once every container with a line on screen reached its start", () => {
    expect(olderCursor(oldest, new Set(["a", "b", "c"]))).toBeUndefined();
  });
});

describe("mergeByTime", () => {
  test("puts older lines between the lines on screen, not only above them", () => {
    const merged = mergeByTime([of("b", 1_000), of("a", 5_000)], [of("a", 500), of("a", 2_000)]);
    expect(names(merged)).toEqual(["a500", "b1000", "a2000", "a5000"]);
  });
});

describe("reachedStartIn", () => {
  test("names the containers that sent fewer lines than asked for, counted by container", () => {
    const containers = [{ id: "a" }, { id: "b" }, { id: "c" }] as Container[];
    expect(reachedStartIn(containers, [of("a", 1), of("a", 2), of("b", 3)], 2)).toEqual(new Set(["b", "c"]));
  });
});

describe("loadOlderLogs in a merged view", () => {
  test("one request from the cursor, dropping lines on screen and merging the rest by time", async () => {
    vi.mocked(loadBetween).mockClear();
    const containers = ref([
      { id: "a", host: "h" },
      { id: "b", host: "h" },
    ] as Container[]) as Ref<Container[]>;
    const loader = new LoadMoreLogEntry(new Date(), async () => {});
    // b is quiet: its oldest line on screen is far older than a's.
    const messages = shallowRef<LogEntry<LogMessage>[]>([loader, of("b", 1_000), of("a", 5_000), of("a", 6_000)]);
    const loadedOlder = vi.fn();
    const { loadOlderLogs } = useLogLoader(messages, containers, ref(new URLSearchParams()), ref(false), {
      loadedOlder,
    });
    // b's lines in a's window are all on screen already, so only a is asked, for
    // the whole page, and it sends the 100 it was asked for.
    const fromA = Array.from({ length: 100 }, (_, i) => of("a", 2_000 + i));
    vi.mocked(loadBetween).mockResolvedValueOnce({ logs: fromA, signal: new AbortController().signal });

    await loadOlderLogs(loader);

    expect(loadBetween).toHaveBeenCalledTimes(1);
    const [asked, , , to, options] = vi.mocked(loadBetween).mock.lastCall!;
    expect(asked.map((c) => c.id)).toEqual(["a"]);
    expect(to.getTime()).toBe(T0 + 5_000);
    expect(options).toMatchObject({ min: 100, lastSeenId: 5_000 });
    expect(names(messages.value)).toEqual(["loader", "b1000", ...fromA.map((l) => l.message), "a5000", "a6000"]);
    expect(loadedOlder).toHaveBeenLastCalledWith(new Set());

    // a's window now reaches past b's oldest line, so both are asked, from a's new
    // oldest line, and both come back short of the minimum: at their start.
    vi.mocked(loadBetween).mockResolvedValueOnce({ logs: [of("a", 100)], signal: new AbortController().signal });
    await loadOlderLogs(loader);
    const [again, , , nextTo, nextOptions] = vi.mocked(loadBetween).mock.lastCall!;
    expect(again.map((c) => c.id)).toEqual(["a", "b"]);
    expect(nextOptions).toMatchObject({ min: 50 });
    expect(nextTo.getTime()).toBe(T0 + 2_000);
    expect(names(messages.value).slice(0, 3)).toEqual(["loader", "a100", "b1000"]);
    expect(loadedOlder).toHaveBeenLastCalledWith(new Set(["a", "b"]));

    // Every container is at its start: there is nothing older to load.
    await loadOlderLogs(loader);
    expect(loadBetween).toHaveBeenCalledTimes(2);
  });
});

describe("loadSkippedLogs", () => {
  test("keeps a way to load older lines when expanding the run trims the window", async () => {
    const opener = new LoadMoreLogEntry(new Date(), async () => {});
    const skipped = new SkippedLogsEntry(
      new Date(T0 + 500_000),
      500,
      of("a", 400_000),
      of("a", 400_499),
      async () => {},
    );
    const messages = shallowRef<LogEntry<LogMessage>[]>([opener, of("a", 1), skipped]);
    const { loadSkippedLogs } = useLogLoader(
      messages,
      ref([{ id: "a", host: "h" } as Container]) as Ref<Container[]>,
      ref(new URLSearchParams()),
      ref(false),
    );
    const logs = Array.from({ length: config.maxLogs + 1 }, (_, i) => of("a", 400_000 + i));
    vi.mocked(loadBetween).mockResolvedValueOnce({ logs, signal: new AbortController().signal });

    await loadSkippedLogs(skipped);

    expect(messages.value[0]).toBeInstanceOf(LoadMoreLogEntry);
    // A fresh row: the old one may remember a start that has since been trimmed away.
    expect(messages.value[0]).not.toBe(opener);
    expect(messages.value).toHaveLength(config.maxLogs + 1);
    // The run ends at its last skipped line, which the server stops before.
    expect(messages.value.at(-1)?.message).toBe("a400499");
  });
});

describe("loadSkippedLogs trimming a marker", () => {
  test("hands the marker back to the stream", async () => {
    const marker = new DeployLogEntry({ newId: "a" } as ContainerUpdate, new Date(T0));
    const skipped = new SkippedLogsEntry(
      new Date(T0 + 500_000),
      500,
      of("a", 400_000),
      of("a", 400_499),
      async () => {},
    );
    const messages = shallowRef<LogEntry<LogMessage>[]>([
      new LoadMoreLogEntry(new Date(), async () => {}),
      marker,
      of("a", 1),
      skipped,
    ]);
    const markersTrimmed = vi.fn();
    const { loadSkippedLogs } = useLogLoader(
      messages,
      ref([{ id: "a", host: "h" } as Container]) as Ref<Container[]>,
      ref(new URLSearchParams()),
      ref(false),
      { markersTrimmed },
    );
    const logs = Array.from({ length: config.maxLogs + 1 }, (_, i) => of("a", 400_000 + i));
    vi.mocked(loadBetween).mockResolvedValueOnce({ logs, signal: new AbortController().signal });

    await loadSkippedLogs(skipped);

    expect(markersTrimmed).toHaveBeenCalledWith([marker]);
  });
});

describe("loadOlderLogs while the stream flushes", () => {
  const twoContainers = () =>
    ref([
      { id: "a", host: "h" },
      { id: "b", host: "h" },
    ] as Container[]) as Ref<Container[]>;

  test("keeps live lines that arrive during the load, merging older lines into them", async () => {
    const loader = new LoadMoreLogEntry(new Date(), async () => {});
    const messages = shallowRef<LogEntry<LogMessage>[]>([loader, of("a", 5_000), of("b", 6_000)]);
    const { loadOlderLogs } = useLogLoader(messages, twoContainers(), ref(new URLSearchParams()), ref(false));
    vi.mocked(loadBetween).mockImplementationOnce(async () => {
      // A flush lands while the page is in flight.
      messages.value = [...messages.value, of("a", 7_000), of("b", 8_000)];
      return { logs: [of("a", 1_000), of("b", 2_000), of("a", 5_000)], signal: new AbortController().signal };
    });

    await loadOlderLogs(loader);

    expect(names(messages.value)).toEqual(["loader", "a1000", "b2000", "a5000", "b6000", "a7000", "b8000"]);
  });

  test("leaves a fresh window alone when the page lands after it opened", async () => {
    const loader = new LoadMoreLogEntry(new Date(), async () => {});
    const messages = shallowRef<LogEntry<LogMessage>[]>([loader, of("a", 5_000)]);
    const loadedOlder = vi.fn();
    const { loadOlderLogs } = useLogLoader(messages, twoContainers(), ref(new URLSearchParams()), ref(false), {
      loadedOlder,
    });
    const fresh = [new LoadMoreLogEntry(new Date(), async () => {}), of("b", 9_000)];
    vi.mocked(loadBetween).mockImplementationOnce(async () => {
      // A container joins the merged view: the stream reconnects under a new loader.
      messages.value = fresh;
      return { logs: [of("a", 1_000)], signal: new AbortController().signal };
    });

    await loadOlderLogs(loader);

    expect(messages.value).toBe(fresh);
    expect(loadedOlder).not.toHaveBeenCalled();
  });
});

describe("loadOlderLogs telling the row to try again", () => {
  test("says a load that found only lines on screen got somewhere, so the next can page another container", async () => {
    vi.mocked(loadBetween).mockClear();
    const containers = ref([
      { id: "a", host: "h" },
      { id: "b", host: "h" },
    ] as Container[]) as Ref<Container[]>;
    const loader = new LoadMoreLogEntry(new Date(), async () => {});
    // a started recently and all of it is on screen; b has older lines to load.
    const messages = shallowRef<LogEntry<LogMessage>[]>([loader, of("b", 1_000), of("a", 5_000), of("a", 6_000)]);
    const { loadOlderLogs } = useLogLoader(messages, containers, ref(new URLSearchParams()), ref(false));
    const before = messages.value;
    vi.mocked(loadBetween).mockResolvedValueOnce({ logs: [of("a", 5_000)], signal: new AbortController().signal });

    expect(await loadOlderLogs(loader)).toBe("start");
    expect(messages.value).toBe(before);

    vi.mocked(loadBetween).mockResolvedValueOnce({ logs: [of("b", 500)], signal: new AbortController().signal });
    await loadOlderLogs(loader);
    const [asked] = vi.mocked(loadBetween).mock.lastCall!;
    expect(asked.map((c) => c.id)).toEqual(["b"]);
    // Every container is at its start now: nothing to try again for.
    expect(await loadOlderLogs(loader)).toBe(false);
  });
});

describe("loadingMore across overlapping loads", () => {
  test("stays on until the last load in flight finishes", async () => {
    const loader = new LoadMoreLogEntry(new Date(), async () => {});
    const skipped = new SkippedLogsEntry(new Date(T0 + 500_000), 5, of("a", 400_000), of("a", 400_004), async () => {});
    const messages = shallowRef<LogEntry<LogMessage>[]>([loader, of("a", 1_000), skipped]);
    const loadingMore = ref(false);
    const { loadOlderLogs, loadSkippedLogs } = useLogLoader(
      messages,
      ref([{ id: "a", host: "h" } as Container]) as Ref<Container[]>,
      ref(new URLSearchParams()),
      loadingMore,
    );
    type Page = Awaited<ReturnType<typeof loadBetween>>;
    let older!: (page: Page) => void;
    let gap!: (page: Page) => void;
    vi.mocked(loadBetween)
      .mockImplementationOnce(() => new Promise<Page>((r) => (older = r)))
      .mockImplementationOnce(() => new Promise<Page>((r) => (gap = r)));

    const olderDone = loadOlderLogs(loader);
    const gapDone = loadSkippedLogs(skipped);
    expect(loadingMore.value).toBe(true);

    gap({ logs: [], signal: new AbortController().signal });
    await gapDone;
    expect(loadingMore.value).toBe(true);

    older({ logs: [], signal: new AbortController().signal });
    await olderDone;
    expect(loadingMore.value).toBe(false);
  });
});

describe("loadSkippedLogs reaching the last skipped line", () => {
  test("shows the last skipped line, which the server stops before", async () => {
    const last = of("a", 400_004);
    const skipped = new SkippedLogsEntry(new Date(T0 + 500_000), 5, of("a", 400_000), last, async () => {});
    const messages = shallowRef<LogEntry<LogMessage>[]>([new LoadMoreLogEntry(new Date(), async () => {}), skipped]);
    const { loadSkippedLogs } = useLogLoader(
      messages,
      ref([{ id: "a", host: "h" } as Container]) as Ref<Container[]>,
      ref(new URLSearchParams()),
      ref(false),
    );
    // lastSeenId is an exclusive stop on the server.
    const logs = [0, 1, 2, 3].map((i) => of("a", 400_000 + i));
    vi.mocked(loadBetween).mockResolvedValueOnce({ logs, signal: new AbortController().signal });

    await loadSkippedLogs(skipped);

    expect(names(messages.value)).toEqual(["loader", "a400000", "a400001", "a400002", "a400003", "a400004"]);
  });
});

describe("loadOlderLogs past the first container", () => {
  test("reads on in what came before, one reader for the window, and survives a failed page", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const loader = new LoadMoreLogEntry(new Date(), async () => {});
    const messages = shallowRef<LogEntry<LogMessage>[]>([loader, of("a", 5_000)]);
    const next = vi
      .fn()
      .mockRejectedValueOnce(new Error("502"))
      .mockResolvedValueOnce({ lines: [], more: true })
      .mockResolvedValueOnce({ lines: [of("gone", 1_000), of("gone", 5_500)], more: false })
      .mockResolvedValue({ lines: [], more: false });
    const readPast = vi.fn(() => next);
    const { loadOlderLogs } = useLogLoader(
      messages,
      ref([{ id: "a", host: "h" } as Container]) as Ref<Container[]>,
      ref(new URLSearchParams()),
      ref(false),
      { readPast },
    );
    // The container itself is read back to its start first.
    expect(await loadOlderLogs(loader)).toBe("start");
    expect(next).not.toHaveBeenCalled();

    expect(await loadOlderLogs(loader)).toBe(false);
    expect(await loadOlderLogs(loader)).toBe("start");
    expect(await loadOlderLogs(loader)).toBe(true);
    expect(names(messages.value)).toEqual(["loader", "gone1000", "a5000", "gone5500"]);
    expect(await loadOlderLogs(loader)).toBe(false);
    expect(readPast).toHaveBeenCalledOnce();
  });
});

describe("loadOlderLogs, a replaced container the stream leaves out", () => {
  const load = async (rows: LogEntry<LogMessage>[], containers: object[]) => {
    vi.mocked(loadBetween).mockClear();
    const loader = new LoadMoreLogEntry(new Date(T0 + 9_000), async () => {});
    const messages = shallowRef<LogEntry<LogMessage>[]>([loader, ...rows]);
    const list = ref(containers as Container[]) as Ref<Container[]>;
    const { loadOlderLogs } = useLogLoader(messages, list, ref(new URLSearchParams()), ref(false));
    vi.mocked(loadBetween).mockResolvedValueOnce({
      logs: [of("old", 4_000), of("old", 7_000)],
      signal: new AbortController().signal,
    });
    await loadOlderLogs(loader);
    return { shown: names(messages.value), asked: vi.mocked(loadBetween).mock.lastCall! };
  };
  const old = (end: number) => ({ id: "old", host: "h", state: "exited", finishedAt: new Date(T0 + end) });
  const now = { id: "new", host: "h", state: "running", finishedAt: new Date(0) };

  test("one that ran on beside the new one is read from its end", async () => {
    const { shown, asked } = await load([of("new", 5_000), of("new", 6_000)], [old(8_000), now]);
    expect(shown).toEqual(["loader", "old4000", "new5000", "new6000", "old7000"]);
    expect(asked[0].map((c) => c.id)).toEqual(["old"]);
    expect(asked[3].getTime()).toBeGreaterThan(T0 + 8_000);
  });

  test("one that ended before is read from the cursor, with the rest", async () => {
    const { asked } = await load([of("new", 5_000), of("new", 6_000)], [old(4_500), now]);
    expect(asked[0].map((c) => c.id)).toEqual(["old", "new"]);
    expect(asked[3].getTime()).toBe(T0 + 5_000);
  });

  test("a view with no line yet still reads older ones", async () => {
    const { shown } = await load([], [old(8_000), now]);
    expect(shown).toEqual(["loader", "old4000", "old7000"]);
  });
});

test("a past that fails or gives up says so on the row, until it is asked again", async () => {
  const loader = new LoadMoreLogEntry(new Date(), async () => {});
  const messages = shallowRef<LogEntry<LogMessage>[]>([loader, of("a", 5_000)]);
  const next = vi
    .fn()
    .mockRejectedValueOnce(new Error("504"))
    .mockImplementationOnce(async () => {
      expect(loader.past).toBe("cloud");
      return { lines: [], more: false, stopped: true };
    })
    .mockResolvedValueOnce({ lines: [of("gone", 1_000)], more: false });
  const { loadOlderLogs } = useLogLoader(
    messages,
    ref([{ id: "a", host: "h" }] as Container[]) as Ref<Container[]>,
    ref(new URLSearchParams()),
    ref(false),
    { readPast: (row) => ((row.past = "cloud"), next) },
  );
  vi.spyOn(console, "error").mockImplementation(() => {});
  await loadOlderLogs(loader); // a's start
  await loadOlderLogs(loader);
  expect(loader.past).toBe("failed");
  await loadOlderLogs(loader);
  expect(loader.past).toBe("stopped");
  expect(await loadOlderLogs(loader)).toBe(true);
  expect(loader.past).toBe("cloud");
});
