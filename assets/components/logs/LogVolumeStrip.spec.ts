/**
 * @vitest-environment jsdom
 */
import { enableAutoUnmount, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { h, nextTick, ref, shallowRef } from "vue";
import { createI18n } from "vue-i18n";
import type { App } from "@/models/appKey";
import { containerFixture } from "@/testing/containerFixture";
import type { RemovedContainer } from "@/types/generated/container";
import AppPage from "@/components/views/AppPage.vue";
import LogVolumeStrip from "./LogVolumeStrip.vue";

const route = { path: "/app/h/web", query: {} as Record<string, string> };
const push = vi.fn();
vi.mock("vue-router", async (original) => ({
  ...(await original<object>()),
  useRoute: () => route,
  useRouter: () => ({
    push,
    resolve: ({ query }: { query: object }) => ({ fullPath: JSON.stringify(query) }),
  }),
}));

vi.mock("@/composable/ui/media", async (original) => ({ ...(await original<object>()), fitsVolumeStrip: ref(true) }));
const available = ref(false);
const past = shallowRef<Partial<RemovedContainer>[]>([]);
vi.mock("@/composable/cloud/cloudLogSearch", () => ({ useCloudSearchHandoff: () => ({ available }) }));
vi.mock("@/composable/containers/pastContainers", async (original) => ({
  ...(await original<object>()),
  usePastContainers: () => ({ past, load: async () => {} }),
}));

const MINUTE = 60_000;
const NOW = Date.UTC(2026, 11, 30, 12, 0);
const app = (ageMinutes: number) => {
  const created = new Date(NOW - ageMinutes * MINUTE);
  const live = containerFixture({ id: "live", host: "h", name: "web", image: "web:2", state: "running", created });
  return { key: "h/web", path: "h/web", name: "web", copies: [live], all: [live] } as App;
};

let histogram: (from: number, to: number) => Response;
let cloud: () => Response;
const asked = { histogram: 0, cloud: 0 };

// `count` lines in each of 120 bars, as the server sends them.
const bars = (from: number, to: number, extra = {}) =>
  Response.json({
    start: new Date(from).toISOString(),
    width: (to - from) / 1000 / 120,
    total: Array(120).fill(5),
    errors: Array(120).fill(0),
    ...extra,
  });
const storedFrom = (minutesAgo: number, stepMinutes: number) => () => {
  const volume = [];
  for (let at = NOW - minutesAgo * MINUTE; at < NOW; at += stepMinutes * MINUTE)
    volume.push({ ts: at * 1e6, level: "info", count: 7 });
  return Response.json({ volume, stepNs: stepMinutes * MINUTE * 1e6, containers: [] });
};

function render(ageMinutes: number, shownApp = app(ageMinutes)) {
  const wrapper = mount(AppPage, {
    props: { app: shownApp },
    slots: { default: () => h(LogVolumeStrip, { app: shownApp }) },
    global: {
      plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
      stubs: { LogVolumeChart: true },
      provide: { [scrollContextKey as symbol]: { visible: ref(undefined), paused: ref(false) } },
    },
  });
  const chart = () => wrapper.findComponent({ name: "LogVolumeChart" });
  return {
    wrapper,
    shown: () => wrapper.find("[data-testid=volume-strip]").exists(),
    counts: () => chart().props("data") as { start: Date; width: number; total: number[] } | undefined,
    fromCloud: () => wrapper.find("[title='cloud.title']").exists(),
    marks: () => chart().props("marks") as { at: number }[],
  };
}
const pass = async (minutes: number) => {
  await vi.advanceTimersByTimeAsync(minutes * MINUTE);
  await nextTick();
};

enableAutoUnmount(afterEach);

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(NOW);
  asked.histogram = asked.cloud = 0;
  available.value = false;
  past.value = [];
  histogram = bars;
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.spyOn(console, "warn").mockImplementation(() => {});
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      if (url.includes("/api/cloud/logs/volume")) return (asked.cloud++, cloud());
      const { searchParams } = new URL(url, "http://x");
      asked.histogram++;
      return histogram(Date.parse(searchParams.get("from")!), Date.parse(searchParams.get("to")!));
    }),
  );
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("without Dozzle Cloud", () => {
  test("counts the containers still here", async () => {
    const strip = render(60 * 24);
    await pass(0.1);
    expect(strip.counts()?.total).toHaveLength(120);
    expect(asked).toEqual({ histogram: 1, cloud: 0 });
  });

  test("a log that cannot be read has no strip, and is not asked for all the time", async () => {
    histogram = () => new Response("log driver does not support reading", { status: 500 });
    const strip = render(60);
    await pass(0.1);
    expect(strip.shown()).toBe(false);
    await pass(10);
    expect(asked.histogram).toBeLessThanOrEqual(3);

    histogram = bars;
    await pass(6);
    expect(strip.shown()).toBe(true);
  });

  test("a count that stopped short is not started over for every new bar", async () => {
    histogram = (from, to) => bars(from, to, { scannedFrom: new Date(from + (to - from) / 4).toISOString() });
    render(40);
    await pass(10.1);
    expect(asked.histogram).toBeLessThanOrEqual(3);
  });
});

describe("with Dozzle Cloud and containers that are gone", () => {
  beforeEach(() => {
    available.value = true;
    past.value = [
      { id: "gone", name: "web", image: "web:1", host: "h", finishedAt: new Date(NOW - 60 * MINUTE).toISOString() },
    ];
  });

  test("shows what Cloud stored, and asks again only for a whole new bar", async () => {
    cloud = storedFrom(60 * 24 * 14, 180);
    const strip = render(60);
    await pass(0.1);
    expect(strip.counts()?.start.getTime()).toBe(NOW - 14 * 24 * 60 * MINUTE);
    expect(strip.fromCloud()).toBe(true);
    await pass(60);
    expect(asked).toEqual({ histogram: 0, cloud: 1 });
  });

  test("counts here when Cloud cannot answer", async () => {
    cloud = () => new Response("", { status: 502 });
    const strip = render(60);
    await pass(0.1);
    expect(strip.counts()?.start.getTime()).toBe(NOW - 60 * MINUTE);
    expect(strip.fromCloud()).toBe(false);
  });

  test("counts here when Cloud was linked after these containers started", async () => {
    cloud = storedFrom(60, 1);
    const strip = render(60 * 20);
    await pass(0.1);
    expect(strip.counts()?.start.getTime()).toBe(NOW - 20 * 60 * MINUTE);
  });
});

describe("with Dozzle Cloud and nothing gone", () => {
  beforeEach(() => (available.value = true));

  test("a container older than Cloud's window is counted there, not from Docker's disk", async () => {
    cloud = storedFrom(60 * 24 * 14, 180);
    const strip = render(60 * 24 * 23);
    await pass(0.1);
    expect(strip.counts()?.start.getTime()).toBe(NOW - 14 * 24 * 60 * MINUTE);
    expect(asked).toEqual({ histogram: 0, cloud: 1 });
  });

  test("more copies than Cloud counts at once are counted here", async () => {
    cloud = storedFrom(60, 1);
    const many = app(60);
    many.all = Array.from({ length: 201 }, (_, i) => containerFixture({ ...many.all[0], id: `c${i}` }));
    render(60, many);
    await pass(0.1);
    expect(asked).toEqual({ histogram: 201, cloud: 0 });

    past.value = [{ id: "gone", name: "web", image: "web:1", host: "h" }];
    render(60, many);
    await pass(0.1);
    expect(asked).toEqual({ histogram: 402, cloud: 0 });
  });

  test("a container that keeps lines from Cloud is counted here", async () => {
    cloud = storedFrom(60, 1);
    const quiet = app(60);
    quiet.all[0].labels["dev.dozzle.cloud.min_level"] = "warn";
    render(60, quiet);
    await pass(0.1);
    expect(asked).toEqual({ histogram: 1, cloud: 0 });
  });

  test("counts here when Cloud kept only a day of a longer log", async () => {
    cloud = storedFrom(60 * 24, 12);
    const strip = render(60 * 24 * 10);
    await pass(0.1);
    expect(strip.counts()?.start.getTime()).toBe(NOW - 10 * 24 * 60 * MINUTE);

    // The answer will not change, so it is not asked for again.
    await pass(60 * 3);
    expect(asked.cloud).toBe(1);
    expect(asked.histogram).toBeGreaterThan(1);
  });

  test("counts here when Cloud cannot answer", async () => {
    cloud = () => new Response("", { status: 502 });
    const strip = render(60);
    await pass(0.1);
    expect(strip.counts()?.start.getTime()).toBe(NOW - 60 * MINUTE);
  });
});

describe("of a group", () => {
  const group = (size: number) => {
    const shown = app(60);
    shown.all = Array.from({ length: size }, (_, i) => containerFixture({ ...shown.all[0], id: `c${i}` }));
    return { ...shown, key: "/host/h", group: { apps: [shown], href: "/host/h", stream: "", icon: {} } } as App;
  };

  test("is counted on disk up to a size, and has no strip past it", async () => {
    const small = render(60, group(25));
    await pass(0.1);
    expect(small.counts()?.total).toHaveLength(120);
    expect(asked.histogram).toBe(25);

    const large = render(60, group(26));
    await pass(20);
    expect(large.shown()).toBe(false);
    expect(asked.histogram).toBeLessThanOrEqual(25 * 5);
  });

  test("past that size it shows what Cloud has, even when that is not all", async () => {
    available.value = true;
    cloud = storedFrom(60 * 24, 12);
    const strip = render(60, { ...group(60), all: group(60).all.map((c) => ((c.created = new Date(0)), c)) });
    await pass(0.1);
    expect(strip.counts()?.start.getTime()).toBe(NOW - 24 * 60 * MINUTE);
    expect(asked.histogram).toBe(0);
  });

  test("gives up on a count that takes too long, for good", async () => {
    vi.useRealTimers();
    vi.spyOn(AbortSignal, "timeout").mockReturnValue(AbortSignal.abort(new DOMException("", "TimeoutError")));
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_: string, { signal }: RequestInit) => signal?.throwIfAborted()),
    );
    const strip = render(60, group(3));
    await vi.waitFor(() => expect(strip.shown()).toBe(false));
    expect(AbortSignal.timeout).toHaveBeenCalledWith(10_000);
  });
});

describe("going to a time", () => {
  const WIDTH = 1200;
  /** Presses at `from` px and lets go at `to`, over a strip 1200px wide. Returns the time asked for. */
  async function drag(strip: ReturnType<typeof render>, from: number, to = from) {
    const track = strip.wrapper.find("[data-testid=volume-track]");
    Object.assign(track.element, {
      setPointerCapture: () => {},
      hasPointerCapture: () => true,
      getBoundingClientRect: () => ({ left: 0, width: WIDTH, top: 0, bottom: 20 }),
    });
    const fire = async (type: string, clientX: number) => {
      track.element.dispatchEvent(new MouseEvent(type, { clientX, button: 0, bubbles: true }));
      await nextTick();
    };
    await fire("pointerdown", from);
    await fire("pointermove", to);
    expect(push).not.toHaveBeenCalled();
    expect(strip.wrapper.find("[data-testid=volume-picked]").exists()).toBe(true);
    await fire("pointerup", to);
    return push.mock.lastCall![0].query as Record<string, string>;
  }
  beforeEach(() => {
    push.mockClear();
    route.query = { q: "boom", logId: "7", at: "2026-12-30T01:00:00Z" };
  });

  test("lands where the finger was let go, and at the end on live", async () => {
    const strip = render(60 * 20);
    await pass(0.1);
    const { start } = strip.counts()!;
    // What is searched for stays; the line and the moment opened on before do not.
    const middle = start.getTime() + (NOW - start.getTime()) / 2;
    const query = await drag(strip, 100, WIDTH / 2);
    expect(Math.abs(Date.parse(query.at) - middle)).toBeLessThan(MINUTE);
    expect(query).toEqual({ q: "boom", at: query.at });
    push.mockClear();
    expect(await drag(strip, WIDTH - 3)).toEqual({ q: "boom" });
  });

  test("near a deploy, lands on it", async () => {
    available.value = true;
    past.value = [
      { id: "gone", name: "web", image: "web:1", host: "h", finishedAt: new Date(NOW - 60 * MINUTE).toISOString() },
    ];
    cloud = storedFrom(60 * 24, 12);
    const strip = render(60);
    await pass(0.1);
    const [{ at }] = strip.marks();
    const { start, width, total } = strip.counts()!;
    const x = ((at - start.getTime()) / (width * total.length)) * WIDTH;
    expect((await drag(strip, x + 5)).at).toBe(new Date(at).toISOString());
    push.mockClear();
    expect((await drag(strip, x + 20)).at).not.toBe(new Date(at).toISOString());
  });

  test("dragged away from it, nothing happens", async () => {
    const strip = render(60 * 20);
    await pass(0.1);
    const track = strip.wrapper.find("[data-testid=volume-track]");
    Object.assign(track.element, {
      setPointerCapture: () => {},
      hasPointerCapture: () => true,
      getBoundingClientRect: () => ({ left: 0, width: WIDTH, top: 0, bottom: 20 }),
    });
    for (const [type, clientY] of [
      ["pointerdown", 10],
      ["pointermove", 300],
      ["pointerup", 300],
    ] as const)
      track.element.dispatchEvent(new MouseEvent(type, { clientX: 200, clientY, button: 0 }));
    expect(push).not.toHaveBeenCalled();
  });
});
