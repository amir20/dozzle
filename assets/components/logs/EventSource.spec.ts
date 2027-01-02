import { createTestingPinia } from "@pinia/testing";
import { mount } from "@vue/test-utils";
import { useSearchFilter } from "@/composable/logs/search";
import { settings } from "@/stores/settings";
import EventSource, { sources } from "@/testing/eventSourceMock";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { computed, defineComponent, h, nextTick, shallowRef, type Ref } from "vue";
import { createI18n } from "vue-i18n";
import { createRouter, createWebHistory } from "vue-router";
import { default as EventSourceComponent } from "./EventSource.vue";
import SearchStatus from "./SearchStatus.vue";
import IndeterminateBar from "@/components/ui/IndeterminateBar.vue";
import ContainerEventLogItem from "./entries/ContainerEventLogItem.vue";
import DeployLogItem from "./entries/DeployLogItem.vue";
import LoadMoreLogItem from "./entries/LoadMoreLogItem.vue";
import type { TimeRange } from "@/composable/logs/timeRange";
import { allLevels } from "@/composable/logs/logContext";
import LogViewer from "./LogViewer.vue";
import { Container } from "@/models/Container";
import type { App } from "@/models/appKey";
import type { ContainerState } from "@/types/Container";
import { DeployLogEntry, Level, LoadMoreLogEntry, type LogEntry } from "@/models/LogEntry";
import { useCloudConfig } from "@/composable/cloud/cloudConfig";
import { containerFixture } from "@/testing/containerFixture";

// The component is generic over its entity; mount cannot infer that, so pin it to a container.
const Component = EventSourceComponent<Container>;

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", maxLogs: 400, authProvider: "none", hosts: [{ name: "localhost", id: "localhost" }] },
  withBase: (path: string) => path,
}));

/**
 * @vitest-environment jsdom
 */
describe("<ContainerEventSource />", () => {
  const search = useSearchFilter();

  beforeEach(() => {
    global.EventSource = EventSource;
    // @ts-ignore
    window.scrollTo = vi.fn();
    Element.prototype.scrollIntoView = vi.fn();
    global.IntersectionObserver = class IntersectionObserver {
      observe = vi.fn();
      disconnect = vi.fn();
      unobserve = vi.fn();
      takeRecords = vi.fn();
      root = null;
      rootMargin = "";
      thresholds = [];
    } as any;
    vi.useFakeTimers();
    vi.setSystemTime(1560336942459);
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  function createLogEventSource(
    {
      searchFilter = "",
      hourStyle = "auto",
      state = "running",
      timeRange = { kind: "live" },
      entity,
      streamSource = useContainerStream,
      levels = ["info"],
      paused = false,
    }: {
      searchFilter?: string | undefined;
      hourStyle?: "auto" | "24" | "12";
      state?: ContainerState;
      timeRange?: TimeRange;
      // Swapped by a parent re-render: setProps cannot carry a Container, whose fields are refs.
      entity?: Ref<Container>;
      streamSource?: typeof useContainerStream;
      levels?: Level[];
      // The reader has scrolled up.
      paused?: boolean;
    } = {
      hourStyle: "auto",
    },
  ) {
    settings.value.hourStyle = hourStyle;
    search.searchQueryFilter.value = searchFilter;
    if (searchFilter) {
      search.showSearch.value = true;
    }

    const router = createRouter({
      history: createWebHistory("/"),
      routes: [
        {
          path: "/",
          component: {
            template: "Test from createLogEventSource",
          },
        },
        {
          name: "/container/[id].time.[datetime]",
          path: "/container/:id/time/:datetime",
          component: {
            template: "Test from createLogEventSource",
          },
        },
      ],
    });

    const global = {
      plugins: [
        router,
        createTestingPinia({
          createSpy: vi.fn,
          stubActions: false,
          initialState: {
            container: {
              containers: [
                {
                  id: "abc",
                  image: "test:v123",
                  host: "localhost",
                  name: "test",
                  labels: {},
                  created: new Date(0),
                  finishedAt: new Date(0),
                  state: "running",
                },
              ],
            },
          },
        }),
        createI18n({}),
      ],
      components: {
        LogViewer,
      },
      provide: {
        [scrollContextKey as symbol]: {
          paused: computed(() => paused),
          loading: computed(() => false),
          progress: ref(1),
          available: ref(false),
          currentDate: ref(new Date()),
          visible: ref(undefined),
        },
        [loggingContextKey as symbol]: {
          containers: computed(() => [
            {
              id: "abc",
              image: "test:v123",
              host: "localhost",
              created: new Date(0),
              finishedAt: new Date(0),
              state,
            },
          ]),
          streamConfig: reactive({ stdout: true, stderr: true }),
          hasComplexLogs: ref(false),
          loadingMore: ref(false),
          levels: new Set<Level>(levels),
          historical: ref(false),
          caughtUp: ref(!(timeRange.kind === "live" && timeRange.at)),
          timeRange: ref(timeRange),
        },
      },
    };

    if (entity) {
      return mount(
        defineComponent(() => () => h(Component, { streamSource: useContainerStream, entity: entity.value })),
        {
          global,
        },
      );
    }

    return mount(Component, {
      attachTo: document.body,
      global,
      slots: {
        default: `
        <template #scoped="params"><LogViewer :messages="params.messages" :show-container-name="false" :visible-keys="[]" /></template>
        `,
      },
      props: {
        streamSource,
        entity: containerFixture({ id: "abc", state }),
      },
    });
  }

  const sourceUrl = "/api/containers/logs/stream?container=localhost%2Fabc&stdout=1&stderr=1&levels=info";

  test("renders loading correctly", async () => {
    const wrapper = createLogEventSource();
    expect(wrapper.find("ul.animate-pulse").exists()).toBe(true);
  });

  test("should connect to EventSource", async () => {
    const wrapper = createLogEventSource();
    sources[sourceUrl].emitOpen();
    expect(sources[sourceUrl].readyState).toBe(1);
    wrapper.unmount();
  });

  // The stream source is handed a getter over the `entity` prop, so swapping the
  // prop has to reach it and reconnect for the new container.
  test("reconnects when the entity prop changes", async () => {
    const container = (id: string) => containerFixture({ id });
    const entity = shallowRef(container("abc"));
    const wrapper = createLogEventSource({ entity });
    sources[sourceUrl].emitOpen();

    entity.value = container("def");
    await nextTick();
    const otherUrl = sourceUrl.replace("abc", "def");
    expect(sources[otherUrl]).toBeDefined();
    expect(sources[sourceUrl].readyState).toBe(2);
    wrapper.unmount();
  });

  test("should close EventSource", async () => {
    const wrapper = createLogEventSource();
    sources[sourceUrl].emitOpen();
    wrapper.unmount();
    expect(sources[sourceUrl].readyState).toBe(2);
  });

  test("should parse messages", async () => {
    const wrapper = createLogEventSource();
    sources[sourceUrl].emitOpen();
    sources[sourceUrl].emitMessage({
      data: `{"ts":1560336942459, "m":"This is a message.", "id":1, "rm": "This is a message.", "c": "abc"}`,
    });

    vi.runAllTimers();
    await nextTick();

    // @ts-ignore
    const [message, _] = wrapper.vm.messages;
    expect(message).toMatchSnapshot();
  });

  test("keeps an overflowing opening burst when the next batch arrives", async () => {
    const wrapper = createLogEventSource();
    sources[sourceUrl].emitOpen();
    const emit = (id: number) =>
      sources[sourceUrl].emitMessage({
        data: `{"ts":${1560336942459 + id}, "m":"line ${id}", "id":${id}, "rm": "line ${id}", "c": "abc"}`,
      });

    for (let id = 1; id <= 500; id++) emit(id);
    await vi.advanceTimersByTimeAsync(200);
    // @ts-ignore
    const opening = wrapper.vm.messages.length;
    expect(opening).toBe(201);

    emit(501);
    await vi.advanceTimersByTimeAsync(1100);
    // @ts-ignore
    const messages: LogEntry<string>[] = wrapper.vm.messages;
    expect(messages).toHaveLength(opening + 1);
    expect(messages.at(-1)?.message).toBe("line 501");
  });

  // Kubernetes opens with a 500 line tail, over maxLogs, so this is every busy pod.
  test("an opening burst over maxLogs can still load older lines", async () => {
    const wrapper = createLogEventSource();
    sources[sourceUrl].emitOpen();
    for (let id = 1; id <= 500; id++) {
      sources[sourceUrl].emitMessage({
        data: `{"ts":${1560336942459 + id}, "m":"line ${id}", "id":${id}, "rm": "line ${id}", "c": "abc"}`,
      });
    }
    await vi.advanceTimersByTimeAsync(200);
    // @ts-ignore
    const messages: LogEntry<string>[] = wrapper.vm.messages;
    expect(messages[0]).toBeInstanceOf(LoadMoreLogEntry);
    expect(messages[1].message).toBe("line 301");
  });

  test("trimming the window to maxLogs keeps a way to load older lines", async () => {
    const wrapper = createLogEventSource();
    sources[sourceUrl].emitOpen();
    let id = 0;
    const emitBatch = async (count: number) => {
      for (let i = 0; i < count; i++) {
        id++;
        sources[sourceUrl].emitMessage({
          data: `{"ts":${1560336942459 + id}, "m":"line ${id}", "id":${id}, "rm": "line ${id}", "c": "abc"}`,
        });
      }
      await vi.advanceTimersByTimeAsync(1100);
    };

    await emitBatch(5);
    // @ts-ignore
    const opener = wrapper.vm.messages[0];
    expect(opener).toBeInstanceOf(LoadMoreLogEntry);

    for (let i = 0; i < 4; i++) await emitBatch(150);

    // @ts-ignore
    const messages: LogEntry<string>[] = wrapper.vm.messages;
    expect(messages[0]).toBeInstanceOf(LoadMoreLogEntry);
    // A fresh row: the old one may remember a start that has since been trimmed away.
    expect(messages[0]).not.toBe(opener);
    // Same id, so it stays the same row and does not load again just for mounting.
    expect(messages[0].id).toBe(opener.id);
    expect(messages.at(-1)?.message).toBe(`line ${id}`);
  });

  test("keeps the view across a reconnect and drops the replayed tail", async () => {
    const wrapper = createLogEventSource();
    sources[sourceUrl].emitOpen();
    const emit = (id: number) =>
      sources[sourceUrl].emitMessage({
        data: `{"ts":${1560336942459 + id}, "m":"line ${id}", "id":${id}, "rm": "line ${id}", "c": "abc"}`,
      });

    for (let id = 1; id <= 5; id++) emit(id);
    await vi.advanceTimersByTimeAsync(200);
    // @ts-ignore
    const before: LogEntry<string>[] = wrapper.vm.messages;

    // the mock has no static readyState constants
    Object.assign(EventSource, { CONNECTING: 0, OPEN: 1, CLOSED: 2 });
    const dropped = sources[sourceUrl];
    dropped.readyState = 2;
    dropped.emitError();
    await vi.advanceTimersByTimeAsync(2000);
    expect(sources[sourceUrl]).not.toBe(dropped);

    sources[sourceUrl].emitOpen();
    for (let id = 3; id <= 7; id++) emit(id);
    await vi.advanceTimersByTimeAsync(1100);

    // @ts-ignore
    const after: LogEntry<string>[] = wrapper.vm.messages;
    expect(after.slice(0, before.length)).toEqual(before);
    expect(after.slice(before.length).map((m) => m.message)).toEqual(["line 6", "line 7"]);

    // one container's stdout and stderr can be stamped out of delivery order, and a
    // resume must not start sorting them
    sources[sourceUrl].emitMessage({
      data: `{"ts":${1560336942459 + 20}, "m":"line 20", "id":20, "rm": "line 20", "c": "abc"}`,
    });
    sources[sourceUrl].emitMessage({
      data: `{"ts":${1560336942459 + 15}, "m":"line 15", "id":15, "rm": "line 15", "c": "abc"}`,
    });
    await vi.advanceTimersByTimeAsync(1100);
    // @ts-ignore
    expect(wrapper.vm.messages.slice(-2).map((m: LogEntry<string>) => m.message)).toEqual(["line 20", "line 15"]);
    wrapper.unmount();
  });

  // Lines 1 to 3 are on screen, the connection drops, and the replay only reaches back to line 50.
  test.each([
    { name: "starts over", levels: allLevels, paused: false, seen: [50, 51, 52] },
    { name: "stays put for a reader who scrolled up", levels: allLevels, paused: true, seen: [1, 2, 3, 50, 51] },
    { name: "stays put with a level left out", levels: ["info" as Level], paused: false, seen: [1, 2, 3, 50, 51] },
  ])("after more lines than a reconnect replays, $name", async ({ levels, paused, seen }) => {
    const wrapper = createLogEventSource({ levels, paused });
    const url = sourceUrl.replace("&levels=info", levels.map((l) => `&levels=${l}`).join(""));
    const emit = (...ids: number[]) =>
      ids.forEach((id) =>
        sources[url].emitMessage({
          data: `{"ts":${1560336942459 + id}, "m":"line ${id}", "id":${id}, "rm": "line ${id}", "c": "abc"}`,
        }),
      );
    sources[url].emitOpen();
    emit(1, 2, 3);
    await vi.advanceTimersByTimeAsync(200);

    const dropped = sources[url];
    dropped.readyState = 0;
    dropped.emitError();
    dropped.emitOpen();
    emit(50);
    if (sources[url] !== dropped) {
      sources[url].emitOpen();
      emit(50, 51, 52);
    } else emit(51);
    await vi.advanceTimersByTimeAsync(1100);

    // @ts-ignore
    const messages: LogEntry<string>[] = wrapper.vm.messages;
    expect(messages[0]).toBeInstanceOf(LoadMoreLogEntry);
    expect(messages.slice(1).map((m) => m.id)).toEqual(seen);
    wrapper.unmount();
  });

  test("on waking, opens again only a stream that has stopped pinging", async () => {
    const wrapper = createLogEventSource();
    const first = sources[sourceUrl];
    first.emitOpen();
    await vi.advanceTimersByTimeAsync(19_000);
    first.emit("ping");
    await vi.advanceTimersByTimeAsync(19_000);
    document.dispatchEvent(new Event("visibilitychange"));
    expect(first.readyState).toBe(1);

    await vi.advanceTimersByTimeAsync(2_000);
    document.dispatchEvent(new Event("visibilitychange"));
    expect(first.readyState).toBe(2);
    wrapper.unmount();
  });

  describe("opened on a moment in the past", () => {
    const at = new Date(1560336942459 - 60_000);
    const page = (count: number) =>
      Array.from({ length: count }, (_, i) =>
        JSON.stringify({ ts: at.getTime() + i, m: `line ${i}`, id: i + 1, rm: `line ${i}`, c: "abc" }),
      ).join("\n");
    const serve = (count: number) =>
      vi.stubGlobal(
        "fetch",
        vi.fn(async () => new Response(page(count))),
      );
    afterEach(() => vi.unstubAllGlobals());

    test("every reconnect keeps the start of the replay, so old lines stay out of it", async () => {
      serve(3);
      const wrapper = createLogEventSource({ timeRange: { kind: "live", at } });
      await vi.advanceTimersByTimeAsync(500);
      const url = `${sourceUrl}&since=${encodeURIComponent(at.toISOString())}`;
      const first = sources[url];
      first.emitOpen();

      Object.assign(EventSource, { CONNECTING: 0, OPEN: 1, CLOSED: 2 });
      first.readyState = 2;
      first.emitError();
      await vi.advanceTimersByTimeAsync(2000);
      expect(sources[url]).not.toBe(first);
      wrapper.unmount();
    });

    test("lands on the moment when its lines already reach up to now", async () => {
      serve(3);
      const wrapper = createLogEventSource({ timeRange: { kind: "live", at: new Date(at.getTime() + 1) } });
      await vi.advanceTimersByTimeAsync(500);
      // The stream has not opened yet.
      expect(vi.mocked(Element.prototype.scrollIntoView).mock.contexts.map((row) => (row as Element).id)).toEqual([
        "2",
        "2",
      ]);
      wrapper.unmount();
    });

    // Centred, a row taller than the screen shows its middle. Once more when the rows around it are drawn.
    test("lands with the first line in the middle, and again once the rows have their height", async () => {
      serve(3);
      const margins: string[] = [];
      vi.mocked(Element.prototype.scrollIntoView).mockImplementation(function (this: HTMLElement) {
        margins.push(this.style.scrollMarginTop);
      });
      const wrapper = createLogEventSource({ timeRange: { kind: "live", at } });
      await vi.advanceTimersByTimeAsync(500);
      expect(vi.mocked(Element.prototype.scrollIntoView).mock.calls.map(([o]) => o)).toEqual(
        Array(2).fill({ behavior: "instant", block: "start" }),
      );
      expect(margins).toEqual(Array(2).fill(`${window.innerHeight / 2}px`));
      wrapper.unmount();
    });

    test("lands on the moment again when another filter reloads the lines around it", async () => {
      serve(100);
      const wrapper = createLogEventSource({ timeRange: { kind: "live", at } });
      await vi.advanceTimersByTimeAsync(500);
      const scrolled = vi.mocked(Element.prototype.scrollIntoView);
      expect(scrolled).toHaveBeenCalledTimes(2);
      search.searchQueryFilter.value = "line";
      search.showSearch.value = true;
      await vi.advanceTimersByTimeAsync(2000);
      expect(scrolled).toHaveBeenCalledTimes(4);
      search.searchQueryFilter.value = "";
      search.showSearch.value = false;
      await vi.advanceTimersByTimeAsync(1000);
      wrapper.unmount();
    });

    // Scrolled up once, the next page of the removed containers waits for the reader. A filter starts over.
    test("reads the removed containers from the newest again after another filter", async () => {
      const asked: string[] = [];
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: string) => {
          const url = new URL(String(input), "http://x");
          if (url.pathname === "/api/cloud/search/logs") {
            const before = url.searchParams.get("before");
            if (url.searchParams.get("after")) return Response.json({ hits: [], hasMore: false });
            asked.push(before ?? "newest");
            const end = before ? Number(BigInt(before) / 1_000_000n) : at.getTime() + 50_000;
            const hits = Array.from({ length: 200 }, (_, i) => ({
              ts: (end - 1 - i) * 1e6,
              logId: end - i,
              message: `gone ${end - i}`,
              containerId: "gone",
              level: "info",
              stream: "stdout",
            }));
            return Response.json({ hits, hasMore: true, nextBefore: `${end - 200}000000` });
          }
          if (url.pathname === "/api/containers/logs")
            return new Response(JSON.stringify({ ts: at.getTime() + 59_000, m: "here", id: 1, rm: "here", c: "abc" }));
          return Response.json({ containers: [], hits: [], events: [] });
        }),
      );
      useCloudConfig().cloudConfig.value = { linked: true, streamLogs: true } as never;
      const copies = [containerFixture({ id: "abc", name: "shop-web" })];
      const app = ref({ key: "localhost/shop-web", path: "", name: "web", copies, all: copies }) as Ref<App>;
      const removedAt = new Date(at.getTime() + 50_000).toISOString();
      const streamSource = (() => {
        useContainerStore().removedContainers = [
          { id: "gone", name: "shop-web", host: "localhost", image: "i", finishedAt: removedAt, removedAt },
        ] as never;
        return useAppStream(app, shallowRef(new Set()));
      }) as unknown as typeof useContainerStream;
      const wrapper = createLogEventSource({ timeRange: { kind: "live", at }, streamSource });
      await vi.advanceTimersByTimeAsync(1500);
      expect(asked).toHaveLength(1);

      search.searchQueryFilter.value = "a";
      search.showSearch.value = true;
      await vi.advanceTimersByTimeAsync(1500);
      search.searchQueryFilter.value = "";
      search.showSearch.value = false;
      await vi.advanceTimersByTimeAsync(1500);
      const source =
        sources[
          Object.keys(sources).findLast((k) => k.includes("app=localhost%2Fshop-web&") && !k.includes("filter"))!
        ];
      source.emitOpen();
      source.emitMessage({
        data: JSON.stringify({ ts: at.getTime() + 59_000, m: "here", id: 1, rm: "here", c: "abc" }),
      });
      await vi.advanceTimersByTimeAsync(500);
      asked.length = 0;
      // The first goes to the start of the container still here.
      for (let i = 0; i < 2; i++) {
        // @ts-ignore
        void wrapper.vm.messages[0].loadMore();
        await vi.advanceTimersByTimeAsync(500);
      }
      expect(asked[0]).toBe("newest");
      useCloudConfig().cloudConfig.value = null;
      wrapper.unmount();
    });

    test("clearing it keeps the row that loads the lines still to come", async () => {
      serve(100);
      const wrapper = createLogEventSource({ timeRange: { kind: "live", at } });
      await vi.advanceTimersByTimeAsync(500);
      // @ts-ignore
      expect(wrapper.vm.messages.length).toBe(102);
      // @ts-ignore
      wrapper.vm.clear();
      // @ts-ignore
      expect(wrapper.vm.messages.map((m) => m instanceof LoadMoreLogEntry)).toEqual([true]);
      wrapper.unmount();
    });
  });

  test("keeps lines buffered before the first flush when the stream drops", async () => {
    const wrapper = createLogEventSource();
    sources[sourceUrl].emitOpen();
    const emit = (id: number) =>
      sources[sourceUrl].emitMessage({
        data: `{"ts":${1560336942459 + id}, "m":"line ${id}", "id":${id}, "rm": "line ${id}", "c": "abc"}`,
      });

    for (let id = 1; id <= 3; id++) emit(id);
    // the browser retries on its own: same source, still CONNECTING
    sources[sourceUrl].readyState = 0;
    sources[sourceUrl].emitError();
    sources[sourceUrl].emitOpen();
    for (let id = 1; id <= 4; id++) emit(id);
    await vi.advanceTimersByTimeAsync(1100);

    // @ts-ignore
    const messages: LogEntry<string>[] = wrapper.vm.messages;
    expect(messages.slice(1).map((m) => m.message)).toEqual(["line 1", "line 2", "line 3", "line 4"]);
    wrapper.unmount();
  });

  test("puts matches from the gap after a resumed search, not above the view", async () => {
    const wrapper = createLogEventSource({ searchFilter: "line" });
    // the applied filter trails the typed one by a debounce
    await vi.advanceTimersByTimeAsync(1000);
    const url = Object.keys(sources).find((k) => k.includes("filter=line"))!;
    const event = (id: number) => ({
      ts: 1560336942459 + id,
      m: `line ${id}`,
      id,
      rm: `line ${id}`,
      c: "abc",
    });
    sources[url].emitOpen();
    sources[url].emit("logs-backfill", { data: JSON.stringify([event(1), event(2)]) });
    await vi.advanceTimersByTimeAsync(1100);

    sources[url].readyState = 0;
    sources[url].emitError();
    sources[url].emitOpen();
    sources[url].emit("logs-backfill", { data: JSON.stringify([event(0), event(2), event(3), event(4)]) });
    await vi.advanceTimersByTimeAsync(1100);

    // @ts-ignore
    const [head, ...rest]: LogEntry<string>[] = wrapper.vm.messages;
    expect(head).toBeInstanceOf(LoadMoreLogEntry);
    expect(rest.map((m) => m.message)).toEqual(["line 0", "line 1", "line 2", "line 3", "line 4"]);
    search.searchQueryFilter.value = "";
    search.showSearch.value = false;
    wrapper.unmount();
  });

  test("keeps the digits of a large integer in a search's backfill", async () => {
    const wrapper = createLogEventSource({ searchFilter: "line" });
    await vi.advanceTimersByTimeAsync(1000);
    const url = Object.keys(sources).find((k) => k.includes("filter=line"))!;
    sources[url].emitOpen();
    sources[url].emit("logs-backfill", {
      data: '[{"t":"complex","ts":1560336942459,"id":1,"c":"abc","m":{"order_id":1872934567890123457}}]',
    });
    await vi.advanceTimersByTimeAsync(1100);

    // @ts-ignore
    expect(String(wrapper.vm.messages.at(-1).message.order_id)).toBe("1872934567890123457");
    search.searchQueryFilter.value = "";
    search.showSearch.value = false;
    wrapper.unmount();
  });

  test("puts a search's backfill below the load-more row, in time order", async () => {
    const wrapper = createLogEventSource({ searchFilter: "line" });
    await vi.advanceTimersByTimeAsync(1000);
    const url = Object.keys(sources).find((k) => k.includes("filter=line"))!;
    const event = (id: number) => ({ ts: 1560336942459 + id, m: `line ${id}`, id, rm: `line ${id}`, c: "abc" });
    sources[url].emitOpen();
    // The live tail flushes first, and opens the view under the row.
    sources[url].emitMessage({ data: JSON.stringify(event(5)) });
    await vi.advanceTimersByTimeAsync(300);

    sources[url].emit("logs-backfill", { data: JSON.stringify([event(4), event(6)]) });
    sources[url].emit("logs-backfill", { data: JSON.stringify([event(1), event(2)]) });

    // @ts-ignore
    const [head, ...rest]: LogEntry<string>[] = wrapper.vm.messages;
    expect(head).toBeInstanceOf(LoadMoreLogEntry);
    expect(rest.map((m) => m.message)).toEqual(["line 1", "line 2", "line 4", "line 5", "line 6"]);
    search.searchQueryFilter.value = "";
    search.showSearch.value = false;
    wrapper.unmount();
  });

  test("keeps a search's backfill that arrives before the first flush", async () => {
    const wrapper = createLogEventSource({ searchFilter: "line" });
    await vi.advanceTimersByTimeAsync(1000);
    const url = Object.keys(sources).find((k) => k.includes("filter=line"))!;
    const event = (id: number) => ({ ts: 1560336942459 + id, m: `line ${id}`, id, rm: `line ${id}`, c: "abc" });
    sources[url].emitOpen();
    sources[url].emit("logs-backfill", { data: JSON.stringify([event(1), event(2)]) });
    sources[url].emitMessage({ data: JSON.stringify(event(5)) });
    await vi.advanceTimersByTimeAsync(300);

    // @ts-ignore
    const [head, ...rest]: LogEntry<string>[] = wrapper.vm.messages;
    expect(head).toBeInstanceOf(LoadMoreLogEntry);
    expect(rest.map((m) => m.message)).toEqual(["line 1", "line 2", "line 5"]);
    search.searchQueryFilter.value = "";
    search.showSearch.value = false;
    wrapper.unmount();
  });

  test("a filtered quiet container can still load older lines", async () => {
    const wrapper = createLogEventSource({ searchFilter: "line" });
    await vi.advanceTimersByTimeAsync(1000);
    const url = Object.keys(sources).find((k) => k.includes("filter=line"))!;
    const event = (id: number) => ({ ts: 1560336942459 + id, m: `line ${id}`, id, rm: `line ${id}`, c: "abc" });
    sources[url].emitOpen();
    // No live line ever comes, so nothing flushes.
    sources[url].emit("logs-backfill", { data: JSON.stringify([event(1), event(2)]) });
    await vi.advanceTimersByTimeAsync(2000);

    // @ts-ignore
    const [head, ...rest]: LogEntry<string>[] = wrapper.vm.messages;
    expect(head).toBeInstanceOf(LoadMoreLogEntry);
    expect(rest.map((m) => m.message)).toEqual(["line 1", "line 2"]);
    search.searchQueryFilter.value = "";
    search.showSearch.value = false;
    wrapper.unmount();
  });

  test("the load-more spinner stops when a load throws", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    let fire!: (entries: { intersectionRatio: number }[]) => void;
    global.IntersectionObserver = class {
      constructor(callback: typeof fire) {
        fire = callback;
      }
      observe = vi.fn();
      disconnect = vi.fn();
      unobserve = vi.fn();
      takeRecords = vi.fn();
    } as any;
    const loader = vi.fn(async () => {
      throw new Error("No loadMoreLogEntry on first item");
    });
    const wrapper = mount(LoadMoreLogItem, {
      props: { logEntry: new LoadMoreLogEntry(new Date(), loader) },
    });
    await nextTick();

    fire([{ intersectionRatio: 1 }]);
    await vi.advanceTimersByTimeAsync(0);
    await nextTick();

    expect(loader).toHaveBeenCalledOnce();
    expect((wrapper.find(".loading").element as HTMLElement).style.display).toBe("none");
    // And the row is live again: the next time it scrolls into view, it loads.
    fire([{ intersectionRatio: 1 }]);
    await vi.advanceTimersByTimeAsync(0);
    expect(loader).toHaveBeenCalledTimes(2);
    wrapper.unmount();
  });

  describe("an app with copies left out", () => {
    const copy = (id: string) => containerFixture({ id, name: `shop-web-${id}` });
    const copies = [copy("a"), copy("b")];
    const app = ref({ key: "localhost/shop/web", path: "", name: "web", copies, all: copies }) as Ref<App>;
    const infoUrl = "/api/apps/logs/stream?app=localhost%2Fshop%2Fweb&stdout=1&stderr=1&levels=info";

    async function open(levels?: Level[]) {
      const hidden = shallowRef<ReadonlySet<string>>(new Set());
      const streamSource = (() => useAppStream(app, hidden)) as unknown as typeof useContainerStream;
      const wrapper = createLogEventSource({ streamSource, levels });
      const url = levels
        ? Object.keys(sources).findLast((k) => k.includes("app=") && k.includes("levels=unknown"))!
        : infoUrl;
      const emit = (c: string, id: number) =>
        sources[url].emitMessage({
          data: `{"ts":${1560336942459 + id}, "m":"${c}${id}", "id":${id}, "rm": "${c}${id}", "c": "${c}"}`,
        });
      const lines = () =>
        // @ts-ignore
        (wrapper.vm.messages as LogEntry<string>[]).filter((m) => m.containerID).map((m) => m.message);
      sources[url].emitOpen();
      emit("a", 1);
      emit("b", 2);
      await vi.advanceTimersByTimeAsync(2000);
      expect(lines()).toEqual(["a1", "b2"]);
      return { wrapper, hidden, emit, lines };
    }

    test("takes their lines away in place, and leaves the window to the others", async () => {
      const { wrapper, hidden, emit, lines } = await open();
      const source = sources[infoUrl];
      hidden.value = new Set(["b"]);
      expect(lines()).toEqual(["a1"]);

      // More than the window holds: these would push the shown line out.
      for (let id = 3; id <= 500; id++) emit("b", id);
      emit("a", 501);
      source.emit("container-event", {
        data: JSON.stringify({ actorId: "b", name: "container-stopped", time: "2026-10-03T10:00:00Z" }),
      });
      await vi.advanceTimersByTimeAsync(2000);
      expect(lines()).toEqual(["a1", "a501"]);
      expect(sources[infoUrl]).toBe(source);
      wrapper.unmount();
    });

    test("puts lines that arrive late, as from a node that comes back, where they belong", async () => {
      const { wrapper, emit, lines } = await open();
      await vi.advanceTimersByTimeAsync(20_000);
      emit("a", 20_000);
      await vi.advanceTimersByTimeAsync(2000);
      emit("b", 5000);
      emit("b", 20_001);
      await vi.advanceTimersByTimeAsync(2000);
      expect(lines()).toEqual(["a1", "b2", "b5000", "a20000", "b20001"]);
      wrapper.unmount();
    });

    test("keeps the lines of a copy beside one on a host whose clock is ahead", async () => {
      const { wrapper, emit, lines } = await open();
      await vi.advanceTimersByTimeAsync(3000);
      const ahead = 120_000;
      // Fills the window.
      for (let i = 0; i < 200; i++) emit("a", 6000 + ahead + i);
      await vi.advanceTimersByTimeAsync(1100);
      for (let i = 200; i < 400; i++) emit("a", 6000 + ahead + i);
      await vi.advanceTimersByTimeAsync(1100);
      for (let second = 10; second < 13; second++) {
        emit("a", second * 1000 + ahead);
        emit("b", second * 1000);
        await vi.advanceTimersByTimeAsync(1100);
      }
      expect(lines().filter((m) => m.startsWith("b"))).toEqual(["b10000", "b11000", "b12000"]);
      wrapper.unmount();
    });

    test("a search whose newest matches are all from a hidden copy can still load older ones", async () => {
      const { wrapper, hidden } = await open();
      hidden.value = new Set(["b"]);
      search.searchQueryFilter.value = "noisy";
      search.showSearch.value = true;
      await vi.advanceTimersByTimeAsync(1000);
      const source = sources[Object.keys(sources).findLast((k) => k.includes("app=") && k.includes("filter=noisy"))!];
      const match = { ts: 1560336942459, m: "b9", id: 9, rm: "b9", c: "b" };
      source.emit("logs-backfill", { data: JSON.stringify([match]) });
      await vi.advanceTimersByTimeAsync(1100);
      // @ts-ignore
      expect(wrapper.vm.messages.map((m) => m instanceof LoadMoreLogEntry)).toEqual([true]);
      search.searchQueryFilter.value = "";
      search.showSearch.value = false;
      await vi.advanceTimersByTimeAsync(1000);
      wrapper.unmount();
    });

    test("puts a copy that answers just after the log opened between the lines of the others", async () => {
      const { wrapper, emit, lines } = await open();
      emit("b", 500);
      await vi.advanceTimersByTimeAsync(300);
      emit("a", 300);
      await vi.advanceTimersByTimeAsync(300);
      expect(lines()).toEqual(["a1", "b2", "a300", "b500"]);
      wrapper.unmount();
    });

    test("opens with the newest 100 lines of them all, and a way to load the rest", async () => {
      const every = Array.from({ length: 80 }, (_, i) => i + 10);
      const { wrapper, emit, lines } = await open(allLevels);
      for (const i of every) emit("a", i * 2);
      await vi.advanceTimersByTimeAsync(300);
      for (const i of every) emit("b", i * 2 + 1);
      await vi.advanceTimersByTimeAsync(300);
      expect(lines()).toHaveLength(100);
      expect(lines()[0]).toBe("a80");
      expect(lines().at(-1)).toBe("b179");
      // @ts-ignore
      expect(wrapper.vm.messages[0]).toBeInstanceOf(LoadMoreLogEntry);

      // Only the opening is cut: what comes while it is followed stays.
      await vi.advanceTimersByTimeAsync(3000);
      for (let id = 4000; id < 4050; id++) emit("a", id);
      await vi.advanceTimersByTimeAsync(1100);
      expect(lines()).toHaveLength(150);
      wrapper.unmount();
    });

    // The row at the top is on screen from the start, so its first load goes out while copies still answer.
    test("older lines asked for while the log opens go in, and stay", async () => {
      const { wrapper, emit, lines } = await open(allLevels);
      for (let id = 100; id < 220; id++) emit("a", id);
      await vi.advanceTimersByTimeAsync(300);
      expect(lines()[0]).toBe("a120");
      const older = { ts: 1560336942459 + 50, m: "a50", id: 50, rm: "a50", c: "a" };
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: string) =>
          String(input).includes("/containers/logs")
            ? new Response(JSON.stringify(older))
            : Response.json({ events: [] }),
        ),
      );
      // @ts-ignore
      const load = (wrapper.vm.messages[0] as LoadMoreLogEntry).loadMore();
      await vi.advanceTimersByTimeAsync(200);
      for (let id = 100; id < 220; id++) emit("b", id);
      await vi.advanceTimersByTimeAsync(4000);
      expect(await load).toBeTruthy();
      expect(lines()).toHaveLength(101);
      expect(lines()[0]).toBe("a50");
      wrapper.unmount();
    });

    test("is cut to 100 lines too when older ones were asked for before every copy answered", async () => {
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: string) =>
          String(input).includes("/containers/logs") ? new Response("") : Response.json({ events: [] }),
        ),
      );
      const streamSource = (() => useAppStream(app, shallowRef(new Set()))) as unknown as typeof useContainerStream;
      const wrapper = createLogEventSource({ streamSource, levels: allLevels });
      const source = sources[Object.keys(sources).findLast((k) => k.includes("app=") && k.includes("levels=unknown"))!];
      const emit = (c: string, id: number) =>
        source.emitMessage({
          data: `{"ts":${1560336942459 + id}, "m":"${c}${id}", "id":${id}, "rm": "${c}${id}", "c": "${c}"}`,
        });
      source.emitOpen();
      // @ts-ignore
      const top = () => wrapper.vm.messages[0] as LoadMoreLogEntry;
      // The row is on screen before any line is.
      const load = top().loadMore();
      emit("a", 1);
      await vi.advanceTimersByTimeAsync(200);
      for (let id = 2; id < 200; id++) emit("b", id);
      await vi.advanceTimersByTimeAsync(4000);
      await load;
      // @ts-ignore
      expect(wrapper.vm.messages).toHaveLength(101);
      wrapper.unmount();
    });

    test("a quiet copy's lines the opening left out do not come back with a dropped connection", async () => {
      const { wrapper, emit, lines } = await open(allLevels);
      for (let id = 10; id < 120; id++) emit("a", id);
      await vi.advanceTimersByTimeAsync(300);
      expect(lines()).not.toContain("b2");
      await vi.advanceTimersByTimeAsync(3000);

      const url = Object.keys(sources).findLast((k) => k.includes("levels=unknown"))!;
      sources[url].readyState = 0;
      sources[url].emitError();
      sources[url].emitOpen();
      emit("b", 2);
      emit("b", 5000);
      await vi.advanceTimersByTimeAsync(2000);
      expect(lines()).not.toContain("b2");
      expect(lines().at(-1)).toBe("b5000");
      wrapper.unmount();
    });

    test("a search picked up after a dropped connection leaves the window to the others too", async () => {
      const { wrapper, hidden, lines } = await open();
      search.searchQueryFilter.value = "line";
      search.showSearch.value = true;
      await vi.advanceTimersByTimeAsync(1000);
      const source = sources[Object.keys(sources).find((k) => k.includes("app=") && k.includes("filter=line"))!];
      const event = (c: string, id: number) => ({ ts: 1560336942459 + id, m: `${c}${id}`, id, rm: `${c}${id}`, c });
      source.emitOpen();
      source.emit("logs-backfill", { data: JSON.stringify([event("a", 1)]) });
      await vi.advanceTimersByTimeAsync(1100);
      hidden.value = new Set(["b"]);
      expect(lines()).toEqual(["a1"]);

      source.readyState = 0;
      source.emitError();
      source.emitOpen();
      const missed = Array.from({ length: 500 }, (_, i) => event("b", i + 2));
      source.emit("logs-backfill", { data: JSON.stringify([...missed, event("a", 502)]) });
      await vi.advanceTimersByTimeAsync(1100);
      expect(lines()).toEqual(["a1", "a502"]);
      search.searchQueryFilter.value = "";
      search.showSearch.value = false;
      wrapper.unmount();
    });

    test("opens the log again when one is shown again, not when one is gone", async () => {
      const { wrapper, hidden } = await open();
      const source = sources[infoUrl];
      hidden.value = new Set(["b", "gone"]);
      await nextTick();
      hidden.value = new Set(["b"]);
      await nextTick();
      expect(sources[infoUrl]).toBe(source);

      hidden.value = new Set();
      await nextTick();
      expect(sources[infoUrl]).not.toBe(source);
      wrapper.unmount();
    });
  });

  describe("live bar", () => {
    test("lights up on an incoming batch and dims once the stream goes quiet", async () => {
      const wrapper = createLogEventSource();
      sources[sourceUrl].emitOpen();
      sources[sourceUrl].emitMessage({
        data: `{"ts":1560336942459, "m":"This is a message.", "id":1, "rm": "This is a message.", "c": "abc"}`,
      });

      // Past the 250ms buffer debounce, so the batch has flushed into messages.
      await vi.advanceTimersByTimeAsync(300);
      expect(wrapper.findComponent(IndeterminateBar).props("intensity")).toBe(1);

      await vi.advanceTimersByTimeAsync(2100);
      expect(wrapper.findComponent(IndeterminateBar).props("intensity")).toBe(0);
    });

    test("is hidden for a stopped container", () => {
      const wrapper = createLogEventSource({ state: "exited" });
      expect(wrapper.findComponent(IndeterminateBar).exists()).toBe(false);
    });
  });

  describe("container events", () => {
    const stopped = (time: string) => ({
      data: JSON.stringify({ actorId: "abc", name: "container-stopped", time }),
    });

    test("a stop replayed by a reconnect is not added twice", async () => {
      const wrapper = createLogEventSource();
      sources[sourceUrl].emitOpen();
      sources[sourceUrl].emit("container-event", stopped("2026-10-03T10:00:00Z"));
      sources[sourceUrl].emit("container-event", stopped("2026-10-03T10:00:00Z"));
      await vi.advanceTimersByTimeAsync(300);
      expect(wrapper.findAllComponents(ContainerEventLogItem)).toHaveLength(1);
    });

    test("a stop before a since floor leaves the range empty", async () => {
      const since = new Date("2026-10-03T10:00:00Z");
      const wrapper = createLogEventSource({ timeRange: { kind: "since", since } });
      const url = Object.keys(sources).find((u) => u.includes("since="))!;
      sources[url].emitOpen();
      sources[url].emit("container-event", stopped("2026-10-03T08:00:00Z"));
      await vi.advanceTimersByTimeAsync(300);
      expect(wrapper.findAllComponents(ContainerEventLogItem)).toHaveLength(0);
    });
  });

  describe("update marker", () => {
    const update = (at: string) => ({
      data: JSON.stringify({
        host: "localhost",
        name: "test",
        oldId: "old",
        newId: "abc",
        imageRef: "test:latest",
        fromDigest: "sha256:aaaaaaaaaaaa1111",
        toDigest: "sha256:bbbbbbbbbbbb2222",
        at,
        source: "schedule",
      }),
    });

    // The update arrives before the new container's first line, and leads it.
    test("puts the update at the top of the new container's lines", async () => {
      const wrapper = createLogEventSource();
      sources[sourceUrl].emitOpen();
      sources[sourceUrl].emit("container-update", update("2019-06-12T10:55:40.000Z"));
      sources[sourceUrl].emitMessage({
        data: `{"ts":1560336942459, "m":"First line.", "id":1, "rm": "First line.", "c": "abc"}`,
      });
      await vi.advanceTimersByTimeAsync(300);

      const marker = wrapper.findComponent(DeployLogItem);
      expect(marker.exists()).toBe(true);
      expect(marker.text()).toContain("aaaaaaaaaaaa");
      expect(marker.text()).toContain("bbbbbbbbbbbb");
      const html = wrapper.html();
      expect(html.indexOf("bbbbbbbbbbbb")).toBeLessThan(html.indexOf("First line."));
    });

    // A container updated a day before the opening tail: placed above it, the
    // marker would become the oldest row and send load-older back to the update.
    test("waits while the window does not reach the update", async () => {
      const wrapper = createLogEventSource();
      sources[sourceUrl].emitOpen();
      sources[sourceUrl].emit("container-update", update("2019-06-11T10:55:40.000Z"));
      sources[sourceUrl].emitMessage({
        data: `{"ts":1560336942459, "m":"First line.", "id":1, "rm": "First line.", "c": "abc"}`,
      });
      await vi.advanceTimersByTimeAsync(300);

      expect(wrapper.findComponent(DeployLogItem).exists()).toBe(false);
      expect(wrapper.html()).toContain("First line.");
    });

    test("a marker replayed by a reconnect is not added twice", async () => {
      const wrapper = createLogEventSource();
      sources[sourceUrl].emitOpen();
      sources[sourceUrl].emit("container-update", update("2019-06-12T10:55:40.000Z"));
      sources[sourceUrl].emit("container-update", update("2019-06-12T10:55:40.000Z"));
      await vi.advanceTimersByTimeAsync(300);
      expect(wrapper.findAllComponents(DeployLogItem)).toHaveLength(1);
    });
  });

  // 600 lines through the whole view: under a second alone, past 5 on a busy machine.
  describe("update marker after a trim", { timeout: 30_000 }, () => {
    const at = "2019-06-12T10:55:40.000Z";
    const updatedAt = Date.parse(at);
    const line = (id: number, ts: number) => ({ ts, m: `line ${id}`, id, rm: `line ${id}`, c: "abc" });
    const deployEvent = {
      ts: updatedAt * 1_000_000,
      containerId: "abc",
      type: "deploy",
      suppressed: false,
      deploy: { deployId: "d1", verdict: "clean" },
    };
    const { cloudConfig } = useCloudConfig();

    // Answers Cloud's alert poll and the load of older lines.
    const stubFetch = (events: unknown[]) =>
      vi.stubGlobal(
        "fetch",
        vi.fn(async (url: string) => ({
          ok: true,
          json: async () => ({ hits: [], events: url.includes("events=1") ? events : [] }),
          text: async () => JSON.stringify(line(1, updatedAt + 1000)),
        })),
      );

    // Opens on the update, then runs well past its slack until the trim takes it.
    async function trimMarkerAway() {
      const wrapper = createLogEventSource();
      sources[sourceUrl].emitOpen();
      sources[sourceUrl].emit("container-update", {
        data: JSON.stringify({ host: "localhost", name: "test", oldId: "old", newId: "abc", at, source: "schedule" }),
      });
      sources[sourceUrl].emitMessage({ data: JSON.stringify(line(2, updatedAt + 2000)) });
      await vi.advanceTimersByTimeAsync(300);
      // @ts-ignore
      const rows = () => wrapper.vm.messages as LogEntry<string>[];
      const markers = () => rows().filter((m) => m instanceof DeployLogEntry);
      expect(markers()).toHaveLength(1);

      let id = 2;
      for (let batch = 0; batch < 4; batch++) {
        for (let i = 0; i < 150; i++) {
          id++;
          sources[sourceUrl].emitMessage({ data: JSON.stringify(line(id, updatedAt + 600_000 + id)) });
        }
        await vi.advanceTimersByTimeAsync(1100);
      }
      expect(markers()).toHaveLength(0);

      const loadOlder = async () => {
        const head = rows()[0] as LoadMoreLogEntry;
        expect(head).toBeInstanceOf(LoadMoreLogEntry);
        const loading = head.loadMore();
        await vi.advanceTimersByTimeAsync(100);
        await loading;
      };
      return { wrapper, markers, loadOlder, rows };
    }

    afterEach(() => {
      cloudConfig.value = null;
      vi.unstubAllGlobals();
    });

    test("comes back when the lines around it reload", async () => {
      stubFetch([]);
      const { wrapper, markers, loadOlder, rows } = await trimMarkerAway();

      await loadOlder();

      expect(markers()).toHaveLength(1);
      expect(rows()[1]).toBe(markers()[0]);
      wrapper.unmount();
    });

    // Inside the slack the marker is older than every line left, so the top is its
    // place in time, and it stays there when older lines load in under it.
    test("trimmed within the slack holds the top, then sits above the reloaded lines", async () => {
      stubFetch([]);
      const wrapper = createLogEventSource();
      sources[sourceUrl].emitOpen();
      sources[sourceUrl].emit("container-update", {
        data: JSON.stringify({ host: "localhost", name: "test", oldId: "old", newId: "abc", at, source: "schedule" }),
      });
      sources[sourceUrl].emitMessage({ data: JSON.stringify(line(2, updatedAt + 2000)) });
      await vi.advanceTimersByTimeAsync(300);

      // @ts-ignore
      const rows = () => wrapper.vm.messages as LogEntry<string>[];
      let id = 2;
      for (let batch = 0; batch < 4; batch++) {
        for (let i = 0; i < 150; i++) {
          id++;
          sources[sourceUrl].emitMessage({ data: JSON.stringify(line(id, updatedAt + 3000 + id)) });
        }
        await vi.advanceTimersByTimeAsync(1100);
      }
      expect(rows().filter((m) => m instanceof DeployLogEntry)).toHaveLength(1);
      expect(rows()[1]).toBeInstanceOf(DeployLogEntry);
      expect(rows()[2].message).not.toBe("line 2");

      const loading = (rows()[0] as LoadMoreLogEntry).loadMore();
      await vi.advanceTimersByTimeAsync(100);
      await loading;

      expect(rows().filter((m) => m instanceof DeployLogEntry)).toHaveLength(1);
      expect(rows()[1]).toBeInstanceOf(DeployLogEntry);
      expect(rows()[2].message).toBe("line 1");
      wrapper.unmount();
    });

    test("is not drawn twice when Cloud knows the update and already judged it", async () => {
      stubFetch([deployEvent]);
      cloudConfig.value = { linked: true } as any;
      const { wrapper, markers, loadOlder } = await trimMarkerAway();

      await loadOlder();

      expect(markers()).toHaveLength(1);
      expect((markers()[0] as DeployLogEntry).verdict?.verdict).toBe("clean");
      // A later poll, with the marker back on screen, must not add Cloud's copy either.
      await vi.advanceTimersByTimeAsync(15_000);
      expect(markers()).toHaveLength(1);
      wrapper.unmount();
    });

    test("gives way to Cloud's copy when that reloads first", async () => {
      stubFetch([deployEvent]);
      const { wrapper, markers, loadOlder } = await trimMarkerAway();
      // Linked only now, so no poll ever saw the marker while it was on screen.
      cloudConfig.value = { linked: true } as any;

      await loadOlder();

      expect(markers()).toHaveLength(1);
      wrapper.unmount();
    });
  });

  describe("search status", () => {
    test("shows no-logs when not searching and the stream is empty", async () => {
      const wrapper = createLogEventSource();
      sources[sourceUrl].emitOpen();

      await vi.advanceTimersByTimeAsync(3500);
      await nextTick();

      expect(wrapper.find('[data-testid="no-logs"]').exists()).toBe(true);
    });

    test("a container with nothing yet, but others before it, keeps the row that reads them", async () => {
      const row = new LoadMoreLogEntry(new Date(), async () => false);
      const streamSource = () => ({
        messages: shallowRef([row]),
        opened: ref(true),
        loading: ref(false),
        error: ref(false),
        searchStatus: ref({ active: false, done: false, matches: 0 }),
      });
      const wrapper = createLogEventSource({ streamSource: streamSource as unknown as typeof useContainerStream });
      await vi.advanceTimersByTimeAsync(3500);
      await nextTick();
      expect(wrapper.find('[data-testid="no-logs"]').exists()).toBe(true);
      expect(wrapper.findComponent(LoadMoreLogItem).exists()).toBe(true);
    });

    test("suppresses no-logs while a search is still running", async () => {
      const wrapper = createLogEventSource();
      sources[sourceUrl].emitOpen();
      sources[sourceUrl].emit("search-status", {
        data: JSON.stringify({ scannedTo: "2026-06-01T14:31:00Z", matches: 0, done: false }),
      });

      vi.advanceTimersByTime(3000);
      await nextTick();

      expect(wrapper.find('[data-testid="no-logs"]').exists()).toBe(false);
      expect(wrapper.findComponent(SearchStatus).exists()).toBe(true);
    });
  });

  describe("render html correctly", () => {
    test("should render messages", async () => {
      const wrapper = createLogEventSource();
      sources[sourceUrl].emitOpen();
      sources[sourceUrl].emitMessage({
        data: `{"ts":1560336942459, "m":"This is a message.", "id":1, "rm": "This is a message.", "c": "abc"}`,
      });

      vi.runAllTimers();
      await nextTick();

      expect(wrapper.find("ul[data-logs]").html()).toMatchSnapshot();
    });

    test("should render dates with 12 hour style", async () => {
      const wrapper = createLogEventSource({ hourStyle: "12" });
      sources[sourceUrl].emitOpen();
      sources[sourceUrl].emitMessage({
        data: `{"ts":1560336942459, "m":"foo bar", "id":1, "rm": "foo bar", "c": "abc"}`,
      });

      vi.runAllTimers();
      await nextTick();

      expect(wrapper.find("ul[data-logs]").html()).toMatchSnapshot();
    });

    test("should render dates with 24 hour style", async () => {
      const wrapper = createLogEventSource({ hourStyle: "24" });
      sources[sourceUrl].emitOpen();
      sources[sourceUrl].emitMessage({
        data: `{"ts":1560336942459, "m":"foo bar", "id":1, "c": "abc"}`,
      });

      vi.runAllTimers();
      await nextTick();

      expect(wrapper.find("ul[data-logs]").html()).toMatchSnapshot();
    });
  });
});
