/**
 * @vitest-environment jsdom
 */
import { createPinia, setActivePinia } from "pinia";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import { createMemoryHistory, createRouter } from "vue-router";
import type { TimeRange } from "@/composable/logs/timeRange";
import { groupApps } from "@/models/appKey";
import { useContainerStore } from "@/stores/container";
import { containerFixture } from "@/testing/containerFixture";
import { EventSourceMock } from "@/testing/eventSourceMock";
import LogPage from "./LogPage.vue";

vi.mock("@/stores/config", () => ({ default: { base: "", hosts: [] }, withBase: (path: string) => path }));

beforeEach(() => {
  vi.stubGlobal("EventSource", EventSourceMock);
  setActivePinia(createPinia());
});

async function open(query: string) {
  let shown: TimeRange | undefined;
  const AppLog = {
    props: ["timeRange"],
    setup: (props: { timeRange?: TimeRange }) => () => {
      shown = props.timeRange;
      return null;
    },
  };
  const store = useContainerStore();
  store.ready = true;
  const [app] = groupApps([containerFixture({ name: "web" })], { hostName: () => "host" });
  const page = { components: { LogPage }, setup: () => ({ app }), template: "<LogPage :app />" };
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: "/", component: page }] });
  await router.push(`/${query}`);
  const i18n = createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false });
  const AppPage = { template: "<div><slot /></div>" };
  mount(
    { template: "<router-view />" },
    { global: { plugins: [router, i18n], stubs: { AppLog, AppPage, Search: true } } },
  );
  await flushPromises();
  return shown;
}

// Every link from an alert, a finding or a shared moment comes in this way.
test("a link to a moment opens the log there, and a plain one is live", async () => {
  const at = "2026-01-02T03:04:05.000Z";
  expect(await open(`?at=${at}`)).toEqual(parseAt(at));
  expect(parseAt(at)).toBeDefined();
  expect(await open("")).toEqual({ kind: "live" });
});
