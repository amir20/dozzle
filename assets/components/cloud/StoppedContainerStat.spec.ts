/**
 * @vitest-environment jsdom
 */
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import BarChart from "@/components/ui/BarChart.vue";
import StoppedContainerStat from "./StoppedContainerStat.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [] },
  withBase: (p: string) => p,
}));

function respond(points: object[]) {
  const fetch = vi.fn(async (_url: string) => new Response(JSON.stringify({ points, bucket: 5000 })));
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

async function render() {
  const wrapper = mount(StoppedContainerStat, {
    props: { host: "local", id: "gone1" },
    global: {
      plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
      stubs: {
        BarChart: true,
        IOCard: { props: ["networkRx"], template: "<span data-testid='io'>{{ networkRx }}</span>" },
      },
    },
  });
  await flushPromises();
  return wrapper;
}

afterEach(() => vi.unstubAllGlobals());

describe("<StoppedContainerStat />", () => {
  test("asks Cloud for the half hour the server ends at the stop, and reads out the last of it", async () => {
    const fetch = respond([
      { ts: 0, cpu: 12.5, memory: 10, memoryUsage: 100 * 1024 ** 2, networkRx: 10 },
      { ts: 5000, cpu: 3.25, memory: 20, memoryUsage: 200 * 1024 ** 2, networkRx: 2048 },
    ]);
    const wrapper = await render();

    expect(fetch.mock.calls[0][0]).toBe("/api/cloud/hosts/local/containers/gone1/metrics?window=30m&buckets=60");
    expect(wrapper.find("[data-testid=stopped-stats]").exists()).toBe(true);
    expect(wrapper.text()).toContain("3.3%");
    expect(wrapper.text()).toContain("200");
    expect(wrapper.find("[data-testid=io]").text()).toBe("2048");
  });

  test("hovering a bar says how long before the exit it was, and leaving clears it", async () => {
    respond(Array.from({ length: 60 }, (_, i) => ({ ts: i * 30_000, cpu: 1, memory: 1, memoryUsage: 1 })));
    const wrapper = await render();
    expect(wrapper.find("[data-testid=stat-hover-time]").exists()).toBe(false);

    // 60 points over 30 bars: bar 10 is points 20-21, so its moment is point 21, 38 samples of 30s before the last.
    const chart = wrapper.findComponent(BarChart);
    chart.vm.$emit("hover-value", 1, 10, 30);
    await flushPromises();
    expect(wrapper.find("[data-testid=stat-hover-time]").text()).toBe("-19m");

    chart.vm.$emit("hover-end");
    await flushPromises();
    expect(wrapper.find("[data-testid=stat-hover-time]").exists()).toBe(false);
  });

  test("draws nothing when Cloud has too little, so the row keeps its shape", async () => {
    respond([{ ts: 0, cpu: 1, memory: 1, memoryUsage: 1 }]);
    expect((await render()).find("[data-testid=stopped-stats]").exists()).toBe(false);
  });

  test("an older Cloud without rates shows no I/O card rather than zeros", async () => {
    respond([
      { ts: 0, cpu: 1, memory: 1, memoryUsage: 1 },
      { ts: 5000, cpu: 1, memory: 1, memoryUsage: 1 },
    ]);
    expect((await render()).find("[data-testid=io]").exists()).toBe(false);
  });
});
