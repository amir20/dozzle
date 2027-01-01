/**
 * @vitest-environment jsdom
 */
import { mount } from "@vue/test-utils";
import { beforeEach, afterEach, describe, expect, test, vi } from "vitest";
import { defineComponent, h, nextTick, provide, ref, shallowRef } from "vue";
import type { App } from "@/models/appKey";
import {
  LastVisitLogEntry,
  LoadMoreLogEntry,
  ReplacedLogEntry,
  SimpleLogEntry,
  SkippedLogsEntry,
  type LogEntry,
  type LogMessage,
} from "@/models/LogEntry";
import { containerFixture } from "@/testing/containerFixture";
import { appPageKey, type AppPage } from "./appPage";
import { countNew, markLastVisit, rememberVisit, useLastVisit, useLastVisitMarker, type LastVisit } from "./lastVisit";
import { loggingContextKey } from "./logContext";
import { scrollContextKey } from "./scrollContext";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [] },
  withBase: (path: string) => path,
}));

const HOUR = 60 * 60_000;
const line = (at: number, id = "a") => new SimpleLogEntry("m", id, at, new Date(at), "info", "stdout", "m");
const loader = () => new LoadMoreLogEntry(new Date(9999), async () => false);
const markedAt = (messages: LogEntry<LogMessage>[]) => messages.findIndex((m) => m instanceof LastVisitLogEntry);

describe("markLastVisit", () => {
  const last = { line: 20, since: 25, opened: 100 };
  const mark = (messages: LogEntry<LogMessage>[], there?: boolean) => markedAt(markLastVisit(messages, last, there));

  test("goes above the first line written since", () => {
    expect(mark([loader(), line(10), line(20), line(30), line(40)])).toBe(3);
  });

  test("goes above the row that says the container was replaced", () => {
    const next = line(30, "b");
    const replaced = new ReplacedLogEntry(next, "1", "2", { id: "a", host: "h" });
    expect(mark([line(20), replaced, next])).toBe(1);
  });

  test("is left out while the place is above the loaded lines, and when nothing is new", () => {
    expect(mark([loader(), line(30)])).toBe(-1);
    expect(mark([line(10), line(20)])).toBe(-1);
    // Written while reading, after the visit began.
    expect(mark([line(20), line(200)])).toBe(-1);
  });

  test("tops the log when it was opened there and nothing older is left", () => {
    expect(mark([loader(), line(30)], true)).toBe(1);
  });
});

describe("countNew", () => {
  const last = { line: 20, opened: 100 };

  test("counts what was written between the visits", () => {
    expect(countNew([line(20), line(30), line(40), line(200)], ["a"], last)).toBe(2);
  });

  test("is unknown while lines can be missing", () => {
    expect(countNew([line(30)], ["a"], last)).toBeUndefined();
    expect(countNew([line(20), line(30, "b")], ["a", "b"], last)).toBeUndefined();
    const skipped = new SkippedLogsEntry(new Date(50), 3, line(30), line(40), async () => {});
    expect(countNew([line(20), skipped], ["a"], last)).toBeUndefined();
  });
});

test("rememberVisit drops the apps visited longest ago", () => {
  let all = {};
  for (let i = 1; i <= 101; i++) all = rememberVisit(all, `app${i}`, { line: i, since: i, left: i });
  expect(Object.keys(all)).toHaveLength(100);
  expect(all).not.toHaveProperty("app1");
});

describe("a visit", () => {
  beforeEach(() => void vi.useFakeTimers());
  afterEach(() => void vi.useRealTimers());

  let key = 0;
  const newApp = () =>
    ({ key: `local/app${key++}`, copies: [], all: [containerFixture({ id: "a", name: "web" })] }) as unknown as App;

  function open(app: App, lines: LogEntry<LogMessage>[], paused = false) {
    const scroll = reactive({ paused, visible: undefined as { from: Date; to: Date } | undefined });
    let visit!: LastVisit;
    let marked!: Ref<LogEntry<LogMessage>[]>;
    const Log = defineComponent(() => {
      marked = useLastVisitMarker(shallowRef(lines));
      return () => h("div");
    });
    const Page = defineComponent(() => {
      visit = useLastVisit(ref(app) as Ref<App>);
      provide(appPageKey, { visit, hiddenIds: ref(new Set()) } as unknown as AppPage);
      provide(scrollContextKey, scroll as never);
      provide(
        loggingContextKey,
        reactive({
          streamConfig: { stdout: true, stderr: true },
          levels: new Set(allLevels),
          caughtUp: true,
          timeRange: { kind: "live" },
        }) as never,
      );
      return () => h(Log);
    });
    const page = mount(Page);
    const see = async (to: number) => {
      scroll.visible = { from: new Date(0), to: new Date(to) };
      await nextTick();
    };
    return { page, visit, marked, see };
  }

  test("is remembered by the newest line on screen, and shown after an hour away", async () => {
    const app = newApp();
    vi.setSystemTime(10 * HOUR);
    const first = open(app, [line(1 * HOUR), line(2 * HOUR), line(3 * HOUR)], true);
    expect(first.visit.last.value).toBeUndefined();
    await first.see(2 * HOUR);
    first.page.unmount();

    vi.setSystemTime(10.5 * HOUR);
    const soon = open(app, [line(2 * HOUR), line(3 * HOUR)], true);
    expect(soon.visit.last.value).toBeUndefined();
    soon.page.unmount();

    vi.setSystemTime(12 * HOUR);
    const later = open(app, [line(2 * HOUR), line(3 * HOUR), line(11 * HOUR)]);
    // Scrolled up when they left, so the lines after theirs are new.
    expect(later.visit.last.value).toMatchObject({ line: 2 * HOUR, since: 2 * HOUR });
    expect(markedAt(later.marked.value)).toBe(1);
    expect(later.visit.count.value).toBe(2);
    await later.see(11 * HOUR);
    later.page.unmount();

    vi.setSystemTime(14 * HOUR);
    const caughtUp = open(app, [line(11 * HOUR)]);
    // Read to the end, so everything up to when they left was seen.
    expect(caughtUp.visit.last.value).toMatchObject({ line: 11 * HOUR, since: 12 * HOUR });
    expect(caughtUp.visit.hasNew.value).toBe(false);
    expect(markedAt(caughtUp.marked.value)).toBe(-1);
    caughtUp.page.unmount();
  });

  test("starts again in a tab left open for an hour", async () => {
    const tab = async (state: string) => {
      vi.spyOn(document, "visibilityState", "get").mockReturnValue(state as DocumentVisibilityState);
      document.dispatchEvent(new Event("visibilitychange"));
      await nextTick();
    };
    vi.setSystemTime(10 * HOUR);
    const { page, visit, marked, see } = open(newApp(), [line(9 * HOUR), line(11 * HOUR)]);
    await see(9 * HOUR);
    await tab("hidden");
    vi.setSystemTime(12 * HOUR);
    await tab("visible");
    expect(visit.last.value).toMatchObject({ line: 9 * HOUR, since: 10 * HOUR });
    expect(markedAt(marked.value)).toBe(1);
    page.unmount();
    vi.restoreAllMocks();
  });
});
