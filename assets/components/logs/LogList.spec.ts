/**
 * @vitest-environment jsdom
 */
import { createTestingPinia } from "@pinia/testing";
import { mount } from "@vue/test-utils";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { nextTick } from "vue";
import { createI18n } from "vue-i18n";
import { createRouter, createWebHistory } from "vue-router";
import { useCloudConfig } from "@/composable/cloud/cloudConfig";
import { REPEATED_ERROR_MIN } from "@/composable/logs/repeatedError";
import { SimpleLogEntry } from "@/models/LogEntry";
import config from "@/stores/config";
import { settings } from "@/stores/settings";
import EventSource from "@/testing/eventSourceMock";
import LogList from "./LogList.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: {
    base: "",
    maxLogs: 400,
    hosts: [],
    enableCloud: true,
    canLinkCloud: true,
    enableNotifications: true,
  },
  withBase: (p: string) => p,
}));

const lines = Array.from(
  { length: REPEATED_ERROR_MIN },
  (_, i) => new SimpleLogEntry("boom", "c1", i + 1, new Date(i + 1), "error", "stdout", "boom"),
);

function render(props: object = { offerCloud: true }) {
  const router = createRouter({ history: createWebHistory(), routes: [{ path: "/", component: { template: "x" } }] });
  return mount(LogList, {
    props: { messages: lines, ...props },
    global: {
      plugins: [
        router,
        createTestingPinia({ createSpy: vi.fn }),
        createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false }),
      ],
      stubs: { SimpleLogItem: true },
    },
  });
}
const offers = (w: ReturnType<typeof render>) => w.findAll("[data-testid=repeated-error]");

describe("<LogList /> repeated error offer", () => {
  beforeEach(() => {
    global.EventSource = EventSource;
    localStorage.clear();
    useCloudConfig().cloudConfig.value = null;
    settings.value.foldRepeats = false;
    Object.assign(config, { canLinkCloud: true });
  });

  test("shows once, under the last occurrence", () => {
    const w = render();
    expect(offers(w)).toHaveLength(1);
    expect(w.findAll("li").at(-1)!.find("[data-testid=repeated-error]").exists()).toBe(true);
  });

  test("still shows when folding draws the repeats as one row", () => {
    settings.value.foldRepeats = true;
    const w = render();
    expect(w.findAll("li")).toHaveLength(2);
    expect(offers(w)).toHaveLength(1);
  });

  test("not once linked, not without the right to link, not in a preview", () => {
    expect(offers(render({}))).toHaveLength(0);
    Object.assign(config, { canLinkCloud: false });
    expect(offers(render())).toHaveLength(0);
    Object.assign(config, { canLinkCloud: true });
    useCloudConfig().cloudConfig.value = { linked: true } as never;
    expect(offers(render())).toHaveLength(0);
  });

  test("no alert action for someone who cannot manage alerts", () => {
    expect(render().find("[data-testid=repeat-alert]").exists()).toBe(true);
    Object.assign(config, { enableNotifications: false });
    const w = render();
    Object.assign(config, { enableNotifications: true });
    expect(w.find("[data-testid=repeat-alert]").exists()).toBe(false);
    expect(w.find("[data-testid=repeat-cause]").exists()).toBe(true);
  });

  test("closing it hides it for good", async () => {
    const w = render();
    await offers(w)[0].findAll("button").at(-1)!.trigger("click");
    await nextTick();
    expect(offers(w)).toHaveLength(0);
    expect(offers(render())).toHaveLength(0);
  });
});
