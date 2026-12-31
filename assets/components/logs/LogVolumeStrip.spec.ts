/**
 * @vitest-environment jsdom
 */
import { enableAutoUnmount, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { nextTick, ref, shallowRef } from "vue";
import { createI18n } from "vue-i18n";
import type { App } from "@/models/appKey";
import { containerFixture } from "@/testing/containerFixture";
import type { RemovedContainer } from "@/types/generated/container";
import LogVolumeStrip from "./LogVolumeStrip.vue";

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

function render(ageMinutes: number) {
  const wrapper = mount(LogVolumeStrip, {
    props: { app: app(ageMinutes) },
    global: {
      plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
      stubs: { LogVolumeChart: true },
      provide: { [scrollContextKey as symbol]: { visible: ref(undefined) } },
    },
  });
  const chart = () => wrapper.findComponent({ name: "LogVolumeChart" });
  return {
    shown: () => wrapper.find("[data-testid=volume-strip]").exists(),
    counts: () => chart().props("data") as { start: Date; total: number[] } | undefined,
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
    await pass(60);
    expect(asked).toEqual({ histogram: 0, cloud: 1 });
  });

  test("counts here when Cloud cannot answer", async () => {
    cloud = () => new Response("", { status: 502 });
    const strip = render(60);
    await pass(0.1);
    expect(strip.counts()?.start.getTime()).toBe(NOW - 60 * MINUTE);
  });

  test("counts here when Cloud was linked after these containers started", async () => {
    cloud = storedFrom(60, 1);
    const strip = render(60 * 20);
    await pass(0.1);
    expect(strip.counts()?.start.getTime()).toBe(NOW - 20 * 60 * MINUTE);
  });
});
