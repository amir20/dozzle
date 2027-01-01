/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { createPinia, setActivePinia } from "pinia";
import { nextTick, watch } from "vue";
import type { Container } from "@/models/Container";
import type { ContainerJson } from "@/types/Container";

const config = vi.hoisted(() => ({
  base: "",
  hosts: [{ name: "localhost", id: "localhost" }],
  maxLogs: 400,
  containers: undefined as unknown[] | undefined,
}));
vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: config,
  withBase: (path: string) => path,
}));

// The store opens an EventSource the moment it is created, so this has to stand in
// for the real one before the module is imported. Driving the store through actual
// events is the point: the accumulation below was a property of how the handlers
// composed, not of any single function.
class FakeEventSource extends EventTarget {
  static last: FakeEventSource | null = null;
  static readonly OPEN = 1;
  readyState = 1;
  onopen: ((e: Event) => void) | null = null;
  constructor(public url: string) {
    super();
    FakeEventSource.last = this;
  }
  close() {
    this.readyState = 2;
  }
  emit(name: string, payload: unknown) {
    this.dispatchEvent(Object.assign(new Event(name), { data: JSON.stringify(payload) }));
  }
}
vi.stubGlobal("EventSource", FakeEventSource);

const trackUsage = vi.hoisted(() => vi.fn());
vi.mock("@/composable/app/usage", () => ({ trackUsage }));

const { useContainerStore } = await import("./container");
const { networkRate } = await import("@/models/Container");
const { useHosts } = await import("./hosts");

function json(id: string, host = "localhost", state = "running"): ContainerJson {
  return {
    id,
    created: new Date().toISOString(),
    startedAt: new Date().toISOString(),
    finishedAt: new Date().toISOString(),
    image: "image",
    name: id,
    command: "cmd",
    host,
    labels: {},
    state,
    cpuLimit: 0,
    memoryLimit: 0,
    mounts: [],
    mountStats: {},
    ports: [],
  } as unknown as ContainerJson;
}

function setup() {
  setActivePinia(createPinia());
  const store = useContainerStore();
  return { store, es: FakeEventSource.last! };
}

describe("container store list reconciliation", () => {
  beforeEach(() => vi.clearAllMocks());

  // Nothing used to remove a container: `destroy` only marks it "deleted", so a tab
  // left open on a host with churn held every container it had ever seen, each with
  // its own stats window. Only a reload freed them.
  test("drops containers a later list for the same host no longer carries", async () => {
    const { store, es } = setup();

    es.emit("containers-changed", [json("a"), json("b"), json("c")]);
    await nextTick();
    expect(store.containers).toHaveLength(3);

    // b and c are destroyed, then the host is re-listed after something starts
    for (const id of ["b", "c"]) {
      es.emit("container-event", { actorId: id, name: "destroy", time: new Date().toISOString() });
    }
    es.emit("containers-changed", [json("a"), json("d")]);
    await nextTick();

    expect(store.containers.map((c) => c.id).sort()).toEqual(["a", "d"]);
  });

  // Only the payload sent on connect covers every host. The rest are one host's list
  // after a start, a rename or a stale-host repair, so treating one as the whole world
  // would evict every other host's containers.
  test("a single host's list never evicts another host", async () => {
    const { store, es } = setup();

    es.emit("containers-changed", [json("a1", "hostA"), json("a2", "hostA"), json("b1", "hostB")]);
    await nextTick();
    expect(store.containers).toHaveLength(3);

    // hostA is re-listed and has lost a2. hostB is not mentioned at all.
    es.emit("containers-changed", [json("a1", "hostA")]);
    await nextTick();

    expect(store.containers.map((c) => c.id).sort()).toEqual(["a1", "b1"]);
  });

  // An empty payload names no host, so there is nothing it can be authoritative about.
  test("an empty list drops nothing", async () => {
    const { store, es } = setup();

    es.emit("containers-changed", [json("a"), json("b")]);
    await nextTick();

    es.emit("containers-changed", []);
    await nextTick();

    expect(store.containers).toHaveLength(2);
  });

  // A container still on the host keeps its identity, and with it the stats history
  // and EMA it has built up. Replacing it on every list would restart both.
  test("a container that survives a list is the same object", async () => {
    const { store, es } = setup();

    es.emit("containers-changed", [json("a")]);
    await nextTick();
    const first = store.containers[0];

    es.emit("containers-changed", [json("a"), json("b")]);
    await nextTick();

    expect(store.containers.find((c) => c.id === "a")).toBe(first);
  });

  // A start reaches the store only as a re-list, so a container that already exists
  // has to pick up its new run's times from it.
  test("a re-list refreshes when a known container started and finished", async () => {
    const { store, es } = setup();

    es.emit("containers-changed", [json("a", "localhost", "exited")]);
    await nextTick();

    const restarted = { ...json("a"), startedAt: "2030-01-01T00:00:00Z", finishedAt: "2029-12-31T00:00:00Z" };
    es.emit("containers-changed", [restarted]);
    await nextTick();

    expect(store.containers[0].startedAt.toISOString()).toBe("2030-01-01T00:00:00.000Z");
    expect(store.containers[0].finishedAt.toISOString()).toBe("2029-12-31T00:00:00.000Z");
  });

  // The server measures sizes on its own schedule and sends each as an update. A later
  // list without a size must not blank a size already shown.
  test("a measured size arrives as an update and survives a list without one", async () => {
    const { store, es } = setup();

    es.emit("containers-changed", [json("a")]);
    await nextTick();
    expect(store.containers[0].sizeRw).toBeUndefined();

    es.emit("container-updated", { ...json("a"), sizeRw: 2048 });
    await nextTick();
    expect(store.containers[0].sizeRw).toBe(2048);

    es.emit("containers-changed", [json("a"), json("b")]);
    await nextTick();
    expect(store.containers.find((c) => c.id === "a")?.sizeRw).toBe(2048);
  });

  // The Disk column is the layer plus the volumes. Volumes arrive on their own, much
  // later, and an update without them means the container has none any more.
  test("volumes add to the disk total and clear when an update drops them", async () => {
    const { store, es } = setup();

    es.emit("containers-changed", [json("a")]);
    await nextTick();
    expect(store.containers[0].diskTotal).toBeUndefined();

    const volume = { name: "data", destination: "/data", size: 3000, links: 1 };
    es.emit("container-updated", { ...json("a"), volumes: [volume] });
    await nextTick();
    expect(store.containers[0].diskTotal).toBe(3000);

    es.emit("container-updated", { ...json("a"), sizeRw: 100, volumes: [volume] });
    await nextTick();
    expect(store.containers[0].diskTotal).toBe(3100);

    es.emit("container-updated", { ...json("a"), sizeRw: 100 });
    await nextTick();
    expect(store.containers[0].diskTotal).toBe(100);
  });
});

describe("a tab out of sight", () => {
  const show = async (state: DocumentVisibilityState) => {
    Object.defineProperty(document, "visibilityState", { value: state, configurable: true });
    document.dispatchEvent(new Event("visibilitychange"));
    await nextTick();
  };
  beforeEach(() => {
    vi.useFakeTimers();
    trackUsage.mockClear();
  });
  afterEach(async () => {
    await show("visible");
    vi.useRealTimers();
  });

  test("closes the stream after a minute and opens it again when it is shown", async () => {
    const { store, es } = setup();
    es.onopen?.(new Event("open"));
    es.emit("containers-changed", [json("a")]);

    await show("hidden");
    vi.advanceTimersByTime(59_000);
    expect(es.readyState).toBe(1);
    vi.advanceTimersByTime(1_000);
    expect(es.readyState).toBe(2);
    expect(store.containers).toHaveLength(1);

    await show("visible");
    const again = FakeEventSource.last!;
    expect(again).not.toBe(es);
    again.onopen?.(new Event("open"));
    expect(trackUsage).not.toHaveBeenCalledWith("stream.reconnect");
    // A connection that is lost after that still counts.
    again.onopen?.(new Event("open"));
    expect(trackUsage).toHaveBeenCalledWith("stream.reconnect");
  });

  test("starts the stats over, so what was missed is no burst", async () => {
    const { store, es } = setup();
    const totals = ["networkRxTotal", "networkTxTotal", "diskReadTotal", "diskWriteTotal"];
    const at = (second: number) => Object.fromEntries(totals.map((k) => [k, second * 1000]));
    // The history goes over the wire as the steps between its points.
    const history = (from: number) => ({
      ...Object.fromEntries(totals.map((k) => [k, [from * 1000, 1000]])),
      ...{ cpu: [from, from], memory: [0, 0], memoryUsage: [0, 0] },
    });
    es.onopen?.(new Event("open"));
    es.emit("containers-changed", [{ ...json("a"), stats: history(1) }]);
    const key = store.containers[0].historyKey;

    es.onopen?.(new Event("open"));
    es.emit("containers-changed", [{ ...json("a"), stats: history(3600) }]);
    es.emit("container-stat", { id: "a", cpu: 1, memory: 0, memoryUsage: 0, ...at(3602) });
    const [a] = store.containers;
    expect(networkRate(a as Container, true)).toEqual({ rx: 1000, tx: 1000 });
    expect(a.statsHistory.at(-4)?.cpu).toBe(0);
    expect(a.sampledStats).toBe(3);
    // Totals over several containers go by this.
    expect(a.historyKey).not.toBe(key);

    es.onopen?.(new Event("open"));
    es.emit("containers-changed", [json("a")]);
    es.emit("container-stat", { id: "a", cpu: 1, memory: 0, memoryUsage: 0, ...at(7200) });
    expect(networkRate(a as Container)).toBeUndefined();
  });

  test("keeps the stream when it is shown again within the minute", async () => {
    const { es } = setup();
    await show("hidden");
    vi.advanceTimersByTime(30_000);
    await show("visible");
    vi.advanceTimersByTime(120_000);
    expect(FakeEventSource.last).toBe(es);
    expect(es.readyState).toBe(1);
  });

  test("lets go of it when it was opened in the background", async () => {
    await show("hidden");
    const { es } = setup();
    vi.advanceTimersByTime(60_000);
    expect(es.readyState).toBe(2);
  });
});

describe("the list that came with the page", () => {
  beforeEach(() => void (config.containers = [json("a"), json("gone")]));
  afterEach(() => void (config.containers = undefined));

  test("shows at once, and the stream's first list takes over without replacing what stays", async () => {
    const { store, es } = setup();
    expect(store.containers.map((c) => c.id)).toEqual(["a", "gone"]);
    // Something missing from it is not gone until the stream says so.
    expect(store.ready).toBe(false);
    const [a] = store.containers;

    es.onopen?.(new Event("open"));
    es.emit("containers-changed", [json("a"), json("b")]);
    await nextTick();
    expect(store.ready).toBe(true);
    expect(store.containers.map((c) => c.id)).toEqual(["a", "b"]);
    expect(store.containers[0]).toBe(a);
    expect(store.containers.some((c) => c.isNew)).toBe(false);
  });

  test("does not group the apps again for each container that did not change", async () => {
    const { store, es } = setup();
    const labels = { "com.docker.compose.project": "shop" };
    const list = ["a", "b", "c"].map((id) => ({ ...json(id), labels }));
    es.emit("containers-changed", list);
    const grouped = vi.fn();
    const stop = watch(() => store.apps, grouped, { flush: "sync" });
    es.emit("containers-changed", list);
    expect(grouped).toHaveBeenCalledOnce();
    es.emit("containers-changed", [{ ...list[0], name: "renamed" }, list[1], list[2]]);
    expect(store.apps.map((app) => app.name)).toContain("renamed");
    stop();
  });

  test("gets its stats history from the stream, once", async () => {
    const { store, es } = setup();
    const stats = (cpu: number[]) => ({
      cpu,
      memory: cpu,
      ...Object.fromEntries(
        ["memoryUsage", "networkRxTotal", "networkTxTotal", "diskReadTotal", "diskWriteTotal"].map((k) => [k, cpu]),
      ),
    });
    expect(store.containers[0].sampledStats).toBe(0);

    es.emit("containers-changed", [{ ...json("a"), stats: stats([1, 2, 3]) }]);
    await nextTick();
    const [a] = store.containers;
    expect(a.statsHistory).toHaveLength(300);
    expect(a.statsHistory.slice(-3).map((s) => s.cpu)).toEqual([1, 2, 3]);
    expect(a.sampledStats).toBe(3);
    expect(a.movingAverage.cpu).toBe(3);

    es.emit("containers-changed", [{ ...json("a"), stats: stats([9, 9, 9, 9]) }]);
    await nextTick();
    expect(a.sampledStats).toBe(3);
  });
});

describe("events stream reconnect", () => {
  beforeEach(() => vi.clearAllMocks());

  function reconnect(es: FakeEventSource) {
    es.onopen?.(new Event("open"));
  }

  // Emptying the store on open unmounted every log view gated on a container being
  // there (or on ready), and the remount lost its scroll, older pages and stream.
  test("keeps the containers it has and stays ready until the replay lands", async () => {
    const { store, es } = setup();
    reconnect(es);
    es.emit("containers-changed", [json("a"), json("b")]);
    await nextTick();
    const [a, b] = store.containers;

    reconnect(es);
    await nextTick();
    expect(store.ready).toBe(true);
    expect(store.containers).toEqual([a, b]);

    es.emit("containers-changed", [json("a"), json("b")]);
    await nextTick();
    expect(store.containers[0]).toBe(a);
    expect(store.containers[1]).toBe(b);
  });

  // The list sent on connect covers every host, so a host it no longer names went away
  // (or emptied) while the tab was disconnected and its containers go with it.
  test("the replay drops containers and hosts it no longer carries", async () => {
    const { store, es } = setup();
    reconnect(es);
    es.emit("containers-changed", [json("a1", "hostA"), json("b1", "hostB")]);
    await nextTick();

    reconnect(es);
    es.emit("containers-changed", [json("a1", "hostA")]);
    await nextTick();

    expect(store.containers.map((c) => c.id)).toEqual(["a1"]);
  });

  // The replay is not news. A container that started while the tab was disconnected
  // is not one the person just watched appear.
  test("nothing in the replay is flagged as new, but later lists are", async () => {
    const { store, es } = setup();
    reconnect(es);
    es.emit("containers-changed", [json("a")]);
    await nextTick();

    reconnect(es);
    es.emit("containers-changed", [json("a"), json("b")]);
    await nextTick();
    expect(store.containers.find((c) => c.id === "b")?.isNew).toBe(false);

    es.emit("containers-changed", [json("a"), json("b"), json("c")]);
    await nextTick();
    expect(store.containers.find((c) => c.id === "c")?.isNew).toBe(true);
  });
});

test("the containers of a host that left no longer run, and keep their name for the lines on screen", async () => {
  const { store, es } = setup();
  es.onopen?.(new Event("open"));
  es.emit("containers-changed", [json("a"), json("b", "node-2")]);
  es.emit("update-host", { id: "node-2", removed: true });
  await nextTick();

  expect(store.visibleContainers.map((c) => c.id)).toEqual(["a"]);
  expect(store.apps).toHaveLength(1);
  expect(store.findContainerById("b")?.name).toBe("b");

  // Drained nodes come back.
  es.emit("containers-changed", [json("b", "node-2")]);
  await nextTick();
  expect(store.apps).toHaveLength(2);
});

describe("host metrics", () => {
  // The 15s metrics tick used to go out as update-host, which replaces the whole
  // host. The local client's raw Host() has no `available` and no swarm `type`, so
  // every tick marked the local host offline and hid the metrics it carried.
  test("a host-metrics tick leaves availability and type alone", async () => {
    const { es } = setup();
    const { hosts } = useHosts();
    Object.assign(hosts.value.localhost!, { available: true, type: "swarm" });

    es.emit("host-metrics", { id: "localhost", metricsAvailable: true, load1: 0.5, uptime: 3600, diskTotal: 100 });
    await nextTick();

    expect(hosts.value.localhost).toMatchObject({
      available: true,
      type: "swarm",
      metricsAvailable: true,
      load1: 0.5,
      uptime: 3600,
      diskTotal: 100,
    });
  });

  test("a tick for an unknown host adds nothing", async () => {
    const { es } = setup();
    const { hosts } = useHosts();

    es.emit("host-metrics", { id: "ghost", metricsAvailable: true });
    await nextTick();

    expect(hosts.value.ghost).toBeUndefined();
  });
});

describe("container store recent updates", () => {
  const update = (newId: string, at: string) => ({
    host: "localhost",
    name: "web",
    oldId: "old",
    newId,
    imageRef: "nginx:latest",
    at,
    source: "schedule",
  });

  // The server replays its recent updates on every connect, so a reconnect sends
  // ones the megaphone already lists.
  test("keeps each update once, newest first", async () => {
    const { store, es } = setup();

    es.emit("container-update", update("a", "2026-10-20T10:00:00Z"));
    es.emit("container-update", update("b", "2026-10-21T10:00:00Z"));
    es.emit("container-update", update("a", "2026-10-20T10:00:00Z"));
    await nextTick();

    expect(store.recentUpdates.map((u) => u.newId)).toEqual(["b", "a"]);
  });

  test("keeps at most 20", async () => {
    const { store, es } = setup();

    for (let i = 0; i < 25; i++) {
      es.emit("container-update", update(`c${i}`, new Date(Date.UTC(2026, 9, 1, i)).toISOString()));
    }
    await nextTick();

    expect(store.recentUpdates).toHaveLength(20);
    expect(store.recentUpdates[0].newId).toBe("c24");
  });

  test("keeps the last scheduled clean up", async () => {
    const { store, es } = setup();

    es.emit("auto-prune", { at: "2026-10-21T04:00:00Z", spaceReclaimed: 1024 });
    await nextTick();

    expect(store.lastAutoPrune).toEqual({ at: "2026-10-21T04:00:00Z", spaceReclaimed: 1024 });

    es.emit("auto-prune", null);
    await nextTick();

    expect(store.lastAutoPrune).toBeUndefined();
  });
});

test("the exit code comes with the list, with a live die, and goes when the container runs again", async () => {
  const { store, es } = setup();
  es.emit("containers-changed", [{ ...json("a", "localhost", "exited"), exitCode: 1 }, json("b")]);
  await nextTick();
  expect(store.findContainerById("a").exitCode).toBe(1);

  const die = { name: "die", time: new Date().toISOString(), actorAttributes: { exitCode: "3" } };
  es.emit("container-event", { ...die, actorId: "b" });
  expect(store.findContainerById("b")).toMatchObject({ state: "exited", exitCode: 3 });

  es.emit("containers-changed", [json("a"), json("b")]);
  await nextTick();
  expect(store.findContainerById("b")).toMatchObject({ state: "running", exitCode: 0 });
});

test("a crash loop is restarting between its runs, until it is stopped", async () => {
  const { store, es } = setup();
  es.emit("containers-changed", [json("a")]);
  await nextTick();

  const event = { actorId: "a", time: new Date().toISOString() };
  es.emit("container-event", { ...event, name: "die", actorAttributes: { exitCode: "3", restarting: "true" } });
  expect(store.findContainerById("a")).toMatchObject({ state: "restarting", exitCode: 3 });
  expect(store.visibleContainers.map((c) => c.id)).toEqual(["a"]);
  es.emit("containers-changed", [json("a")]);
  expect(store.findContainerById("a")).toMatchObject({ state: "running", isNew: false });
  es.emit("container-event", { ...event, name: "die", actorAttributes: { exitCode: "3", restarting: "true" } });
  es.emit("container-event", { ...event, name: "stop" });
  expect(store.findContainerById("a")).toMatchObject({ state: "exited", exitCode: 3 });
  expect(store.visibleContainers).toEqual([]);
});
