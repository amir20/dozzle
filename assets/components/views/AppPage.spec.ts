/**
 * @vitest-environment jsdom
 */
import { createPinia, setActivePinia } from "pinia";
import { mount } from "@vue/test-utils";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { inject } from "vue";
import { createI18n } from "vue-i18n";
import { createMemoryHistory, createRouter } from "vue-router";
import { appPageKey, type AppPage as Page } from "@/composable/logs/appPage";
import { groupApps, type App } from "@/models/appKey";
import { containerFixture } from "@/testing/containerFixture";
import { EventSourceMock } from "@/testing/eventSourceMock";
import AppPage from "./AppPage.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [] },
  withBase: (path: string) => path,
}));

const DAY = 24 * 60 * 60_000;
const fetch = vi.fn<(url: string) => Promise<Response>>();

beforeEach(() => {
  vi.useFakeTimers({ now: new Date("2026-12-31T12:00:00Z") });
  setActivePinia(createPinia());
  fetch.mockReset();
  vi.stubGlobal("fetch", fetch);
  vi.stubGlobal("EventSource", EventSourceMock);
});
afterEach(() => vi.useRealTimers());

// Lines only in the last hours of the window, however long that is.
const lastHours = (hours: number) => async (url: string) => {
  const q = new URL(url, "http://localhost").searchParams;
  const [from, to] = [Date.parse(q.get("from")!), Date.parse(q.get("to")!)];
  const width = (to - from) / 100;
  const total = Array.from({ length: 100 }, (_, i) => (from + (i + 1) * width > to - hours * 3_600_000 ? 5 : 0));
  return Response.json({ start: new Date(from).toISOString(), width: width / 1000, total, errors: total.map(() => 0) });
};

async function open(app: App) {
  let page: Page | undefined;
  const Child = { setup: () => ((page = inject(appPageKey)), () => null) };
  mount(
    { components: { AppPage, Child }, setup: () => ({ app }), template: "<AppPage :app><Child /></AppPage>" },
    {
      global: {
        plugins: [
          createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false }),
          createRouter({ history: createMemoryHistory(), routes: [{ path: "/", component: Child }] }),
        ],
      },
    },
  );
  await vi.advanceTimersByTimeAsync(1000);
  return page!;
}

const old = (id: string) => containerFixture({ id, name: id, created: new Date(Date.now() - 300 * DAY) });

test("without Cloud, Docker's own lines are counted, and again from where they start", async () => {
  fetch.mockImplementation(lastHours(6));
  const [app] = groupApps([old("a")], { hostName: () => "host" });
  const page = await open(app);
  const urls = fetch.mock.calls.map(([url]) => url);
  expect(urls.every((url) => url.includes("/containers/a/logs/histogram"))).toBe(true);
  expect(urls.length).toBeGreaterThan(1);
  expect(page.hidden.value).toBe(false);
  expect(page.volume.value!.start.getTime()).toBeGreaterThan(Date.now() - 7 * DAY);
});

test("without Cloud, a log that cannot be counted has no strip", async () => {
  vi.spyOn(console, "error").mockImplementation(() => {});
  fetch.mockImplementation(async () => new Response("no such driver", { status: 500 }));
  const [app] = groupApps([old("a")], { hostName: () => "host" });
  const page = await open(app);
  expect(page.volume.value).toBeUndefined();
  expect(page.hidden.value).toBe(true);
});
