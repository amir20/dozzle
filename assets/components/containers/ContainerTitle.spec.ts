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

async function render(container: ReturnType<typeof containerFixture>, path = `/container/${container.id}`) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/container/:id", name: "/container/[id]", component: { template: "<div />" } },
      { path: "/app/:path(.*)", name: "/app/[...path]", component: { template: "<div />" } },
    ],
  });
  await router.push(path);
  return mount(ContainerTitle, {
    props: { container },
    global: {
      plugins: [router, createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
      stubs: {
        Popover: { template: "<div data-testid='switcher'><slot name='trigger' /><slot /></div>" },
        ContainerAbout: true,
        RelativeTime: true,
        ContainerIcon: true,
        ContainerLink: true,
        ContainerLinkHint: true,
        VolumeWarning: true,
      },
    },
  });
}

const rows = (wrapper: Awaited<ReturnType<typeof render>>) =>
  wrapper.findAll("[data-testid=switcher] li a").map((a) => a.attributes("href"));
const active = (wrapper: Awaited<ReturnType<typeof render>>) =>
  wrapper.findAll("[data-testid=switcher] a.is-active").map((a) => a.attributes("href"));
const appPage = "/app/localhost/shop_api.1";

describe("ContainerTitle menu", () => {
  test("starts with the whole app, then the containers it replaced", async () => {
    const store = useContainerStore();
    store.containers.push(containerFixture({ id: "live1", name: "shop_api.1", host: "localhost" }));
    store.removedContainers.push(gone("old1"), gone("old2"));

    // As in the left nav: what runs, then what is gone.
    const all = [appPage, "/container/live1", "/container/old1", "/container/old2"];
    const live = await render(store.containers[0], appPage);
    expect(rows(live)).toEqual(all);
    expect(active(live)).toEqual([appPage]);

    // A removed one's page has the way back to the app.
    const removed = await render(
      containerFixture({ id: "old1", name: "shop_api.1", host: "localhost", state: "deleted" as never }),
    );
    expect(rows(removed)).toEqual(all);
    expect(active(removed)).toEqual(["/container/old1"]);
  });

  test("lists every copy, whatever its name", async () => {
    const store = useContainerStore();
    const labels = { "com.docker.compose.project": "shop", "com.docker.compose.service": "api" };
    for (const n of [1, 2])
      store.containers.push(containerFixture({ id: `c${n}`, name: `shop-api-${n}`, host: "localhost", labels }));
    const wrapper = await render(store.containers[0]);
    expect(new Set(rows(wrapper))).toEqual(new Set(["/app/localhost/shop/api", "/container/c1", "/container/c2"]));
    expect(active(wrapper)).toEqual(["/container/c1"]);
  });

  test("a removed container with no app left lists the others of its name", async () => {
    useContainerStore().removedContainers.push(gone("old1"), gone("old2"));
    const wrapper = await render(
      containerFixture({ id: "old1", name: "shop_api.1", host: "localhost", state: "deleted" as never }),
    );
    expect(rows(wrapper)).toEqual(["/container/old1", "/container/old2"]);
  });

  test("a lone container has no menu", async () => {
    const wrapper = await render(containerFixture({ id: "solo", name: "solo" }));
    expect(wrapper.find("[data-testid=switcher]").exists()).toBe(false);
  });

  test("shows the newest five of Cloud's, and the rest on demand", async () => {
    const ids = ["c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8"];
    const fetch = vi.fn(
      async () => new Response(JSON.stringify({ containers: ids.map(gone), total: ids.length, windowNs: 1 })),
    );
    vi.stubGlobal("fetch", fetch);
    const store = useContainerStore();
    store.containers.push(containerFixture({ id: "live1", name: "shop_api.1", host: "localhost" }));

    const wrapper = await render(store.containers[0], appPage);
    await vi.waitFor(() => expect(rows(wrapper)).toHaveLength(7));
    expect(fetch).toHaveBeenCalledExactlyOnceWith("/api/cloud/containers/removed?name=shop_api.1", expect.anything());
    await wrapper.find("[data-testid=removed-older]").trigger("click");
    expect(rows(wrapper)).toHaveLength(10);
    expect(wrapper.find("[data-testid=removed-older]").exists()).toBe(false);
  });

  test("asks again when the page moves to another container, and reads every page", async () => {
    const pages: Record<string, object> = {
      "name=shop_api.1": { containers: [gone("p1")], nextBefore: 7 },
      "name=shop_api.1&before=7": { containers: [gone("p2")] },
    };
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string) => new Response(JSON.stringify(pages[url.split("?")[1]] ?? {}))),
    );
    const store = useContainerStore();
    store.containers.push(
      containerFixture({ id: "solo", name: "solo", host: "localhost" }),
      containerFixture({ id: "live1", name: "shop_api.1", host: "localhost" }),
    );
    const wrapper = await render(store.containers[0]);
    expect(rows(wrapper)).toEqual([]);
    await wrapper.setProps({ container: store.containers[1] });
    await vi.waitFor(() => expect(rows(wrapper)).toEqual(expect.arrayContaining(["/container/p1", "/container/p2"])));

    // The log wants the same records: one answer serves both.
    const asked = vi.mocked(fetch).mock.calls.length;
    await store.askRemoved("shop_api.1");
    expect(fetch).toHaveBeenCalledTimes(asked);
  });

  test("a pinned container next to an open app is not the app", async () => {
    const store = useContainerStore();
    const labels = { "com.docker.compose.project": "shop", "com.docker.compose.service": "api" };
    for (const n of [1, 2])
      store.containers.push(containerFixture({ id: `c${n}`, name: `shop-api-${n}`, host: "localhost", labels }));
    store.containers.push(containerFixture({ id: "live1", name: "shop_api.1", host: "localhost" }));
    const wrapper = await render(store.containers[0], appPage);
    expect(active(wrapper)).toEqual(["/container/c1"]);
  });
});

vi.mock("@/composable/cloud/cloudLogSearch", () => ({
  useCloudSearchHandoff: () => ({ available: ref(true), open: () => {} }),
}));
