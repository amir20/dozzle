/**
 * @vitest-environment jsdom
 */
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import { createMemoryHistory, createRouter } from "vue-router";
import type { RemovedContainer } from "@/types/generated/container";
import { containerFixture } from "@/testing/containerFixture";
import ContainerTitle from "./ContainerTitle.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [{ name: "localhost", id: "localhost" }] },
  withBase: (path: string) => path,
}));

const gone = (id: string): RemovedContainer => ({
  id,
  name: `shop_api.1.${id.padEnd(25, "x")}`,
  host: "localhost",
  image: "acme/api",
  finishedAt: "2026-11-29T14:01:00Z",
  removedAt: "2026-11-29T14:02:05Z",
});

beforeEach(() => {
  setActivePinia(createPinia());
  // The store opens its event stream on creation; jsdom has none, and nothing here needs it.
  vi.stubGlobal(
    "EventSource",
    class {
      addEventListener() {}
      close() {}
    },
  );
});

async function render(container: ReturnType<typeof containerFixture>) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: "/container/:id", name: "/container/[id]", component: { template: "<div />" } }],
  });
  await router.push(`/container/${container.id}`);
  return mount(ContainerTitle, {
    props: { container },
    global: {
      plugins: [router, createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
      stubs: {
        Popover: { template: "<div data-testid='switcher'><slot name='trigger' /><slot /></div>" },
        RelativeTime: true,
        ContainerIcon: true,
        ContainerLink: true,
        ContainerLinkHint: true,
        VolumeWarning: true,
      },
    },
  });
}

describe("ContainerTitle same-name menu", () => {
  test("a removed page lists the live and removed namesakes, itself included, like the live page does", async () => {
    const store = useContainerStore();
    store.containers.push(containerFixture({ id: "live1", name: "shop_api.1" }));
    store.removedContainers.push(gone("old1"), gone("old2"));

    const live = await render(store.containers[0]);
    const removed = await render(containerFixture({ id: "old1", name: "shop_api.1", state: "deleted" as never }));

    for (const wrapper of [live, removed]) {
      expect(wrapper.find("[data-testid=switcher]").exists()).toBe(true);
      expect(wrapper.findAll("[data-testid=switcher] li a")).toHaveLength(3);
      expect(wrapper.find("button .badge").text()).toBe("3");
    }
  });

  test("a container just destroyed is listed once, not again as its own removed record", async () => {
    const store = useContainerStore();
    store.containers.push(containerFixture({ id: "old1", name: "shop_api.1", state: "deleted" as never }));
    store.removedContainers.push(gone("old1"));

    const wrapper = await render(store.containers[0]);
    expect(wrapper.find("[data-testid=switcher]").exists()).toBe(false);
  });

  test("a removed page with no local record still links to its live namesake", async () => {
    const store = useContainerStore();
    store.containers.push(containerFixture({ id: "live1", name: "shop_api.1" }));

    const wrapper = await render(containerFixture({ id: "cloudonly", name: "shop_api.1", state: "deleted" as never }));
    expect(wrapper.findAll("[data-testid=switcher] li a")).toHaveLength(1);
    expect(wrapper.find("button .badge").text()).toBe("2");
  });

  test("a lone container has no menu", async () => {
    const wrapper = await render(containerFixture({ id: "solo", name: "solo" }));
    expect(wrapper.find("[data-testid=switcher]").exists()).toBe(false);
  });
});

vi.mock("@/composable/cloud/cloudLogSearch", () => ({
  useCloudSearchHandoff: () => ({ available: ref(true), open: () => {} }),
}));

describe("ContainerTitle history from Cloud", () => {
  const page = (ids: string[], total: number, nextBefore?: number) =>
    new Response(JSON.stringify({ containers: ids.map(gone), total, nextBefore, windowNs: 1 }));

  test("lists the newest five, then loads older ones from Cloud on demand", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(page(["c1", "c2", "c3", "c4", "c5"], 8, 42))
      .mockResolvedValueOnce(page(["c6", "c7", "c8"], 3));
    vi.stubGlobal("fetch", fetch);
    const store = useContainerStore();
    store.containers.push(containerFixture({ id: "live1", name: "shop_api.1" }));

    const wrapper = await render(store.containers[0]);
    await vi.waitFor(() => expect(wrapper.find("[data-testid=removed-older]").exists()).toBe(true));
    expect(fetch.mock.calls[0][0]).toBe("/api/cloud/containers/removed?name=shop_api.1&limit=5");
    expect(wrapper.findAll("[data-testid=switcher] li a")).toHaveLength(6);
    expect(wrapper.find("button .badge").text()).toBe("9");
    expect(wrapper.find("[data-testid=removed-older]").text()).toBe("removed-container.older");

    await wrapper.find("[data-testid=removed-older]").trigger("click");
    await vi.waitFor(() => expect(wrapper.findAll("[data-testid=switcher] li a")).toHaveLength(9));
    expect(fetch.mock.calls[1][0]).toBe("/api/cloud/containers/removed?name=shop_api.1&before=42&limit=5");
    expect(wrapper.find("[data-testid=removed-older]").exists()).toBe(false);
  });
});
