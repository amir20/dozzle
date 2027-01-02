/**
 * @vitest-environment jsdom
 */
import { effectScope, ref, shallowRef, type Ref } from "vue";
import { flushPromises } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import type { Container } from "@/models/Container";
import { LoadMoreLogEntry, SimpleLogEntry, type LogEntry, type LogMessage } from "@/models/LogEntry";
import { loadBetween } from "./loadBetween";
import { useMomentLogs } from "./momentLogs";

vi.mock("./loadBetween", () => ({ loadBetween: vi.fn() }));

const T0 = Date.UTC(2026, 9, 2, 3, 0, 0);
const at = new Date(T0 + 1_000);

// What each container wrote, served the way the server does: `min` lines up to `to`, or
// the first `maxStart` from `from`, for every container asked.
let written: LogEntry<LogMessage>[] = [];
const line = (c: string, ms: number, n = 0) =>
  new SimpleLogEntry(`${c}${ms}${n ? `#${n}` : ""}`, c, ms * 1000 + n, new Date(T0 + ms), "info", "stdout", "l");
const every = (c: string, from: number, count: number, step: number) =>
  Array.from({ length: count }, (_, i) => line(c, from + i * step));

function serve() {
  vi.mocked(loadBetween).mockImplementation(async (containers, _params, from, to, { min, maxStart } = {}) => {
    const logs = containers.flatMap((c) => {
      const own = written.filter((l) => l.containerID === c.id && l.date <= to);
      return min ? own.slice(-min) : own.filter((l) => l.date >= from).slice(0, maxStart);
    });
    logs.sort((a, b) => a.date.getTime() - b.date.getTime());
    return { logs, signal: new AbortController().signal };
  });
}

type Options = Parameters<typeof useMomentLogs>[0];
function setup(ids: string[], more: Pick<Options, "past" | "startsLater"> = {}) {
  const messages = shallowRef<LogEntry<LogMessage>[]>([]);
  const goLive = vi.fn();
  const reopen = vi.fn();
  const scope = effectScope();
  const { open } = scope.run(() =>
    useMomentLogs({
      at,
      messages,
      containers: ref(ids.map((id) => ({ id }) as Container)) as Ref<Container[]>,
      params: ref(new URLSearchParams()),
      loadingMore: ref(false),
      loadOlderLogs: async () => false,
      withAlerts: async (logs) => logs,
      goLive,
      reopen,
      ...more,
    }),
  )!;
  const texts = () => messages.value.filter((m) => !(m instanceof LoadMoreLogEntry)).map((m) => m.message);
  const bottom = () => messages.value.at(-1) as LoadMoreLogEntry;
  return { messages, goLive, reopen, open, scope, texts, bottom };
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(T0 + 3_600_000);
  serve();
});
afterEach(() => vi.useRealTimers());

describe("useMomentLogs", () => {
  test("opens around the moment, then reads on to now without a gap or a repeat, and goes live once", async () => {
    // One busy copy and one slow one, whose pages end at different times.
    written = [...every("a", 0, 450, 10), ...every("b", 5, 60, 70)];
    const { open, goLive, texts, bottom, messages } = setup(["a", "b"]);
    await open();
    expect(goLive).not.toHaveBeenCalled();
    expect(messages.value[0].id).not.toBe(bottom().id);

    for (let i = 0; i < 40 && !goLive.mock.calls.length; i++) {
      await bottom().loadMore();
      // Whatever is on screen is complete up to its last line, in time order.
      const last = messages.value.findLast((m) => m instanceof SimpleLogEntry)!.date;
      const upTo = written.filter((l) => l.date >= at && l.date <= last);
      expect(new Set(texts())).toEqual(new Set([...texts(), ...upTo.map((l) => l.message)]));
      const times = messages.value.filter((m) => m instanceof SimpleLogEntry).map((m) => m.date.getTime());
      expect(times).toEqual([...times].sort((x, y) => x - y));
    }

    expect(goLive).toHaveBeenCalledOnce();
    expect(texts()).toHaveLength(new Set(texts()).size);
    expect(texts()).toEqual(expect.arrayContaining(written.filter((l) => l.date >= at).map((l) => l.message)));
    expect(bottom()).not.toBeInstanceOf(LoadMoreLogEntry);
  });

  test("reads on in time order around newer lines of a removed container", async () => {
    written = every("a", 0, 450, 10);
    const { open, goLive, bottom, messages } = setup(["a"]);
    await open();
    // Scrolling up brought these in, from a container that stopped after the page on screen ends.
    messages.value = [...messages.value.slice(0, -1), ...every("gone", 3_005, 3, 10), bottom()];
    for (let i = 0; i < 40 && !goLive.mock.calls.length; i++) await bottom().loadMore();
    const times = messages.value.filter((m) => m instanceof SimpleLogEntry).map((m) => m.date.getTime());
    expect(times).toEqual([...times].sort((x, y) => x - y));
  });

  test("gets past more lines in one millisecond than a page holds", async () => {
    written = [...Array.from({ length: 300 }, (_, i) => line("a", 2_000, i + 1)), line("a", 3_000)];
    const { open, goLive, texts, bottom } = setup(["a"]);
    await open();
    for (let i = 0; i < 10 && !goLive.mock.calls.length; i++) await bottom().loadMore();
    expect(texts()).toHaveLength(301);
    expect(goLive).toHaveBeenCalledOnce();
  });

  test("keeps the order within a millisecond that two pages share", async () => {
    const burst = Array.from({ length: 50 }, (_, i) => line("a", 2_000, i + 1));
    written = [...every("a", 1_000, 80, 10), ...burst, line("a", 3_000)];
    const { open, goLive, texts, bottom } = setup(["a"]);
    await open();
    for (let i = 0; i < 10 && !goLive.mock.calls.length; i++) await bottom().loadMore();
    expect(texts().filter((t) => String(t).startsWith("a2000"))).toEqual(burst.map((l) => l.message));
  });

  test("a page that fails offers to try again", async () => {
    written = every("a", 0, 450, 10);
    const { open, texts, bottom } = setup(["a"]);
    await open();
    const shown = texts().length;
    vi.spyOn(console, "error").mockImplementationOnce(() => {});
    vi.mocked(loadBetween).mockRejectedValueOnce(new Error("network"));
    await bottom().loadMore();
    expect(bottom().past).toBe("failed");
    await bottom().loadMore();
    expect(bottom().past).toBeUndefined();
    expect(texts().length).toBeGreaterThan(shown);
  });

  test("a moment with nothing after it is live at once", async () => {
    written = [line("a", 500)];
    const { open, goLive, texts } = setup(["a"]);
    await open();
    expect(texts()).toEqual(["a500"]);
    expect(goLive).toHaveBeenCalledWith(at);
  });

  test("a failed load says so and can be tried again, rather than show the live log", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    vi.mocked(loadBetween).mockRejectedValue(new Error("offline"));
    const { open, goLive, messages, bottom, reopen } = setup(["a"]);
    await open();
    expect(goLive).not.toHaveBeenCalled();
    expect(messages.value).toHaveLength(1);
    expect(bottom().past).toBe("failed");
    await bottom().loadMore();
    expect(reopen).toHaveBeenCalledOnce();
  });

  test("a view that was left opens no stream", async () => {
    written = [line("a", 500)];
    const { open, goLive, scope, messages } = setup(["a"]);
    const done = open();
    scope.stop();
    await done;
    await flushPromises();
    expect(goLive).not.toHaveBeenCalled();
    expect(messages.value).toEqual([]);
  });

  test("crosses from a container that is gone to the one after it, and on to now", async () => {
    const gone = every("gone", 0, 300, 10);
    written = every("a", 3_050, 150, 10);
    const { open, goLive, texts, bottom } = setup(["a"], {
      past: {
        onFrom: async (from) => {
          const lines = gone.filter((l) => l.date >= from);
          const page = lines.slice(0, 40);
          return { lines: page, end: lines.length > 40 ? page.at(-1)!.date.getTime() : undefined };
        },
        older: async () => ({ lines: gone.filter((l) => l.date < at).slice(-30), more: true }),
      },
    });
    await open();
    expect(texts()[0]).toBe("gone700");
    expect(goLive).not.toHaveBeenCalled();
    for (let i = 0; i < 40 && !goLive.mock.calls.length; i++) await bottom().loadMore();
    expect(texts()).toEqual([...gone.slice(70), ...written].map((l) => l.message));
    expect(goLive).toHaveBeenCalledOnce();
  });

  // Dozzle Cloud's lines, `step` ms a read, all hidden by the filter until `until`.
  const hidden = (step: number, until: number) => ({
    onFrom: vi.fn(async (from: Date) =>
      from.getTime() < T0 + until ? { lines: [], end: from.getTime() + step } : { lines: [] },
    ),
    older: async () => ({ lines: [], more: false }),
  });

  test("reads on past lines the filter hides, down to now", async () => {
    written = [line("a", 9_000)];
    const { open, goLive, texts } = setup(["a"], { past: hidden(1_000, 4_000) });
    await open();
    expect(texts()).toEqual(["a9000"]);
    expect(goLive).toHaveBeenCalledOnce();
  });

  test("asks whether to go on after enough lines the filter hides, and goes on from there", async () => {
    written = [line("a", 9_000)];
    const past = hidden(1_000, 8_000);
    const { open, goLive, texts, bottom } = setup(["a"], { past });
    await open();
    expect(goLive).not.toHaveBeenCalled();
    expect(bottom().past).toBe("stopped");
    expect(past.onFrom).toHaveBeenCalledTimes(5);
    await bottom().loadMore();
    expect(texts()).toEqual(["a9000"]);
    expect(past.onFrom.mock.calls.map(([from]) => from.getTime() - T0)).toEqual([
      1_000, 2_000, 3_000, 4_000, 5_000, 6_000, 7_000, 8_000,
    ]);
    expect(goLive).toHaveBeenCalledOnce();
  });

  test("stops at the moment when Dozzle Cloud fails, and goes on from there once it answers", async () => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
    const gone = every("gone", 2_000, 5, 100);
    written = [...every("a", 500, 3, 100), ...every("a", 5_000, 3, 100)];
    const onFrom = vi.fn().mockRejectedValueOnce(new Error("504")).mockResolvedValue({ lines: gone });
    const { open, goLive, texts, bottom } = setup(["a"], {
      past: { onFrom, older: async () => ({ lines: [], more: false }) },
    });
    await open();
    // Lines from later on would pass for the moment asked for.
    expect(texts()).toEqual(["a500", "a600", "a700"]);
    expect(bottom().past).toBe("failed");
    expect(goLive).not.toHaveBeenCalled();
    await bottom().loadMore();
    expect(texts()).toEqual([...written.slice(0, 3), ...gone, ...written.slice(3)].map((l) => l.message));
    expect(goLive).toHaveBeenCalledOnce();
  });

  test("with nothing to show while Dozzle Cloud fails, offers to open the moment again", async () => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
    written = every("a", 5_000, 3, 100);
    const down = async () => Promise.reject(new Error("504"));
    const { open, goLive, messages, bottom, reopen } = setup(["a"], { past: { onFrom: down, older: down } });
    await open();
    expect(messages.value).toEqual([expect.objectContaining({ past: "failed" })]);
    expect(goLive).not.toHaveBeenCalled();
    await bottom().loadMore();
    expect(reopen).toHaveBeenCalledOnce();
  });

  test("shows the moment, and that older lines failed, when only those did", async () => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
    written = every("a", 1_000, 3, 100);
    const startsLater = vi.fn();
    const older = async () => Promise.reject(new Error("504"));
    const { open, goLive, texts, messages } = setup(["a"], {
      past: { onFrom: async () => ({ lines: [] }), older },
      startsLater,
    });
    await open();
    expect(texts()).toEqual(written.map((l) => l.message));
    expect((messages.value[0] as LoadMoreLogEntry).past).toBe("failed");
    expect(goLive).toHaveBeenCalledOnce();
    // Older ones may well be there.
    expect(startsLater).not.toHaveBeenCalled();
  });

  test("reads Dozzle Cloud on both sides of the moment at once", async () => {
    let answer = (_: { lines: [] }) => {};
    const older = vi.fn(async () => ({ lines: [], more: false }));
    const onFrom = () => new Promise<{ lines: [] }>((resolve) => (answer = resolve));
    written = [line("a", 5_000)];
    const done = setup(["a"], { past: { onFrom, older } }).open();
    await flushPromises();
    expect(older).toHaveBeenCalledOnce();
    answer({ lines: [] });
    await done;
  });

  test("does not go into the containers that are gone while this one has older lines", async () => {
    written = every("a", -5_000, 1_000, 10);
    const older = vi.fn();
    const { open } = setup(["a"], { past: { onFrom: async () => ({ lines: [] }), older } });
    await open();
    expect(older).not.toHaveBeenCalled();
  });

  test("says where the log starts when nothing goes back to the moment", async () => {
    const startsLater = vi.fn();
    written = [line("a", 9_000)];
    await setup(["a"], { startsLater }).open();
    expect(startsLater).toHaveBeenCalledWith(new Date(T0 + 9_000));
    written = [line("a", 500), line("a", 9_000)];
    startsLater.mockClear();
    await setup(["a"], { startsLater }).open();
    expect(startsLater).not.toHaveBeenCalled();
  });
});
