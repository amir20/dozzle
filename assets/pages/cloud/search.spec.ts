/**
 * @vitest-environment jsdom
 */
import { mount } from "@vue/test-utils";
import { createPinia } from "pinia";
import config from "@/stores/config";
import { afterEach, describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import { createMemoryHistory, createRouter } from "vue-router";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [], enableCloud: true, canLinkCloud: true },
  withBase: (p: string) => p,
}));

const message = vi.hoisted(() => ({ text: "", available: true, linked: false }));
vi.mock("@/composable/cloud/cloudLogSearch", async () => {
  const { ref } = await import("vue");
  return {
    useCloudLogSearch: () => ({
      results: ref(
        !message.available
          ? []
          : [
              {
                ts: 0,
                hostId: "h",
                containerId: "c",
                containerName: "app",
                message: message.text,
                stream: "stdout",
                level: "info",
              },
            ],
      ),
      loading: ref(false),
      loadingMore: ref(false),
      error: ref(null),
      errorDetail: ref(null),
      available: ref(message.available),
      hasMore: ref(false),
      tookMs: ref(null),
      volume: ref([]),
      stepNs: ref(0),
      windowStart: ref(0),
      total: ref(null),
      loadMore: () => {},
    }),
  };
});
vi.mock("@/stores/container", async () => {
  const { defineStore } = await import("pinia");
  return { useContainerStore: defineStore("cloud-search-test", () => ({ allContainersById: {} })) };
});
vi.mock("@/composable/cloud/cloudConfig", async () => {
  const { ref } = await import("vue");
  return { useCloudConfig: () => ({ cloudConfig: ref(message.linked ? { linked: true } : null) }) };
});

import Search from "./search.vue";

const i18n = createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false, messages: { en: {} } });

async function render(q: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: "/cloud/search", component: Search }],
  });
  await router.push({ path: "/cloud/search", query: { q } });
  return mount(Search, {
    global: {
      plugins: [i18n, router, createPinia()],
      stubs: { PageWithLinks: { template: "<div><slot /></div>" }, SearchInline: true, SearchVolume: true },
    },
  });
}

async function marks(text: string, q: string) {
  message.text = text;
  return (await render(q)).findAll("mark").map((m) => m.text());
}

describe("cloud search highlight", () => {
  test("does not match inside the escaped HTML", async () => {
    expect(await marks("don't", "39")).toEqual([]);
  });

  test("matches characters that get escaped", async () => {
    expect(await marks("a < b & c", "< b &")).toEqual(["< b &"]);
  });
});

describe("cloud search that can't run", () => {
  afterEach(() => {
    message.available = true;
    message.linked = false;
    Object.assign(config, { canLinkCloud: true });
  });

  test.each([
    ["someone who can set it up gets the way there", true],
    ["someone who can't is not offered it", false],
  ])("%s, and nobody is told there were no matches", async (_, canLinkCloud) => {
    message.available = false;
    Object.assign(config, { canLinkCloud });
    const wrapper = await render("timeout");
    expect(wrapper.text()).not.toContain("cloud-search.no-results");
    expect(wrapper.find('a[href="/settings/cloud"]').exists()).toBe(canLinkCloud);
  });

  test("someone who can't change a linked Cloud is told why there is nothing", async () => {
    message.available = false;
    message.linked = true;
    Object.assign(config, { canLinkCloud: false });
    const wrapper = await render("timeout");
    expect(wrapper.text()).toContain("cloud.welcome.streaming-off");
    expect(wrapper.find('a[href="/settings/cloud"]').exists()).toBe(false);
  });
});
