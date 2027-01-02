/**
 * @vitest-environment jsdom
 */
import { defineComponent, ref, shallowRef, type Ref } from "vue";
import { flushPromises, mount } from "@vue/test-utils";
import { createI18n } from "vue-i18n";
import { afterEach, describe, expect, test, vi } from "vitest";
import { HistoricalContainer, type Container } from "@/models/Container";
import { LoadMoreLogEntry, RangeEdgeLogEntry, SimpleLogEntry, type LogEntry, type LogMessage } from "@/models/LogEntry";
import { loadBetween } from "./loadBetween";
import { FETCH_PAGE } from "./logLoader";
import { useHistoricalContainerLog } from "./historicalLogs";

vi.mock("vue-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("vue-router")>()),
  useRoute: () => ({ query: {} }),
  useRouter: () => ({}),
}));

vi.mock("./loadBetween", () => ({
  loadBetween: vi.fn(async () => ({ logs: [], signal: new AbortController().signal })),
}));

// A Cloud-linked instance: decorating a page waits on a request, held here until
// the test lets it go.
let held: (() => void)[] = [];
let hold = false;
vi.mock("@/composable/cloud/alertMerger", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/composable/cloud/alertMerger")>()),
  useAlertMerger: () => ({
    withAlerts: (logs: unknown[]) =>
      hold ? new Promise((resolve) => held.push(() => resolve(logs))) : Promise.resolve(logs),
    decorateVisible: () => {},
    alertsAvailable: ref(true),
  }),
}));

const T0 = Date.UTC(2026, 9, 2, 3, 0, 0);
const of = (c: string, ms: number) => new SimpleLogEntry(`${c}${ms}`, c, ms, new Date(T0 + ms), "info", "stdout", "l");
const page = (logs: LogEntry<LogMessage>[]) => ({ logs, signal: new AbortController().signal });
const container = (id: string) => ({ id, name: id, host: "h" }) as unknown as Container;

const END = new Date(T0 + 60_000);
const range = (id: string, ms: number) => new HistoricalContainer(container(id), new Date(T0 + ms), END);
const full = (c: string, from: number) => Array.from({ length: FETCH_PAGE }, (_, i) => of(c, from + i));

function open(target: Ref<HistoricalContainer>) {
  let api!: ReturnType<typeof useHistoricalContainerLog>;
  mount(
    defineComponent({
      setup() {
        api = useHistoricalContainerLog(target);
        return () => null;
      },
    }),
    { global: { plugins: [createI18n({ legacy: false })] } },
  );
  return api.messages;
}

afterEach(() => {
  hold = false;
  held = [];
  vi.mocked(loadBetween).mockReset();
});

describe("useHistoricalContainerLog", () => {
  test("reads a range a page at a time, up to its end", async () => {
    vi.mocked(loadBetween)
      .mockResolvedValueOnce(page(full("a", 0)))
      .mockResolvedValueOnce(page([of("a", 9_000)]));
    const messages = open(shallowRef(range("a", 0)));
    await flushPromises();
    await (messages.value.at(-1) as LoadMoreLogEntry).loadMore();
    expect(messages.value.at(-2)!.message).toBe("a9000");
    expect(messages.value.at(-1)).toBeInstanceOf(RangeEdgeLogEntry);
  });

  test("leaves a range opened while a page was loading alone", async () => {
    vi.mocked(loadBetween).mockResolvedValueOnce(page(full("a", 0)));
    const target = shallowRef(range("a", 0));
    const messages = open(target);
    await flushPromises();
    hold = true;
    vi.mocked(loadBetween).mockResolvedValueOnce(page([of("a", 9_000)]));
    const newerDone = (messages.value.at(-1) as LoadMoreLogEntry).loadMore();
    await flushPromises();

    // Another container opens; its range lands before the page does.
    hold = false;
    vi.mocked(loadBetween).mockResolvedValueOnce(page([of("b", 7_000)]));
    target.value = range("b", 7_000);
    await flushPromises();
    held[0]();
    await newerDone;

    expect(messages.value.slice(1, -1).map((m) => m.message)).toEqual(["b7000"]);
  });
});
