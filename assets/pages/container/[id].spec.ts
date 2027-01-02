/** @vitest-environment jsdom */
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import { createMemoryHistory, createRouter, type Router } from "vue-router";
import { Container } from "@/models/Container";
import type { ContainerState } from "@/types/Container";
import { useContainerStore } from "@/stores/container";
import ContainerPage from "./[id].vue";
import { containerFixture } from "@/testing/containerFixture";
import type { RemovedContainer } from "@/types/generated/container";
import { ref, type Ref } from "vue";

const cloudAvailable = ref(false);
vi.mock("@/composable/cloud/cloudLogSearch", () => ({
  useCloudSearchHandoff: () => ({ available: cloudAvailable, open: () => {} }),
}));

vi.mock("@/stores/config", () => ({
  default: { base: "", hosts: [{ id: "host", name: "test host" }] },
  withBase: (path: string) => path,
}));

vi.mock("@/stores/container", async () => {
  const { defineStore } = await import("pinia");
  const { shallowRef, computed, ref } = await import("vue");
  const { appHref, appKey, groupApps } = await import("@/models/appKey");
  return {
    useContainerStore: defineStore("container-page-test", () => {
      const containers = shallowRef<Container[]>([]);
      const ready = ref(true);
      const removedContainers = shallowRef<RemovedContainer[]>([]);
      const currentContainer = (id: Ref<string>) => computed(() => containers.value.find((c) => c.id === id.value));
      const removedById = (id: Ref<string>) => computed(() => removedContainers.value.find((c) => c.id === id.value));
      const appByKey = (key: string) =>
        groupApps(containers.value, { hostName: () => "homelab" }).find((a) => a.key === key);
      const soleCopyRoute = (id: string) => {
        const container = containers.value.find((c) => c.id === id);
        const app = container && appByKey(appKey(container));
        return app?.copies.length === 1 && app.copies[0].id === id ? appHref(app.path) : undefined;
      };
      return {
        containers,
        ready,
        currentContainer,
        removedContainers,
        removedById,
        appByKey,
        soleCopyRoute,
        appAt: () => undefined,
      };
    }),
  };
});

const minutesAgo = (m: number) => new Date(Date.now() - m * 60 * 1000);

function container(id: string, state: ContainerState, startedAt: Date, finishedAt: Date) {
  return containerFixture({
    id,
    created: startedAt,
    startedAt,
    finishedAt,
    image: "app:1",
    name: "app",
    command: "/app",
    host: "host",
    state,
  });
}

const oldRunning = () => container("old", "running", minutesAgo(10), new Date(0));
const newRunning = () => container("new", "running", minutesAgo(1), new Date(0));

let router: Router;
let wrapper: VueWrapper;

// The app the server says a gone container belonged to, by container id.
const savedApps: Record<string, string> = {};

async function open(id: string) {
  wrapper?.unmount();
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const app = savedApps[url.split("/")[3]];
      return new Response(JSON.stringify({ app }), { status: app ? 200 : 404 });
    }),
  );
  router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/container/:id", name: "/container/[id]", component: ContainerPage },
      { path: "/app/:path(.*)", name: "/app/[...path]", component: { template: "<div />" } },
    ],
  });
  await router.push({ name: "/container/[id]", params: { id } });
  wrapper = mount(
    { template: "<router-view />" },
    {
      global: {
        plugins: [router, createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
        stubs: { Search: true, ContainerLog: true, NotFound: true, RemovedContainerLog: true },
      },
    },
  );
  await flushPromises();
}

const at = () => router.currentRoute.value.fullPath;

describe("container page forwarding", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    for (const id in savedApps) delete savedApps[id];
    cloudAvailable.value = false;
  });

  test("goes to the app of its only container, once the list has arrived", async () => {
    const store = useContainerStore();
    store.ready = false;
    await open("new");
    expect(at()).toBe("/container/new");

    store.containers = [newRunning()];
    store.ready = true;
    await flushPromises();
    expect(at()).toBe("/app/homelab/app");
  });

  test("one copy of several keeps its own page until it is replaced", async () => {
    const store = useContainerStore();
    store.containers = [oldRunning(), newRunning()];
    await open("old");
    expect(at()).toBe("/container/old");
    expect(shown()).toBe("live");

    store.containers = [container("old", "deleted", minutesAgo(10), minutesAgo(1)), newRunning()];
    await flushPromises();
    expect(at()).toBe("/app/homelab/app");
  });

  test("a stopped swarm task keeps its own page while another task runs", async () => {
    const task = (c: Container) => Object.assign(c, { labels: { "com.docker.swarm.service.name": "web" } });
    useContainerStore().containers = [
      task(container("old", "exited", minutesAgo(10), minutesAgo(1))),
      task(newRunning()),
    ];
    await open("old");
    expect(at()).toBe("/container/old");
    await open("new");
    expect(at()).toBe("/app/swarm/web");
  });

  test("waits for the replacement when it starts after the old one is gone", async () => {
    const store = useContainerStore();
    store.containers = [oldRunning(), newRunning()];
    await open("old");
    store.containers = [];
    await flushPromises();
    expect(at()).toBe("/container/old");
    store.containers = [newRunning()];
    await flushPromises();
    expect(at()).toBe("/app/homelab/app");
  });

  test("a link to a container long gone goes to its app", async () => {
    savedApps.old = "host/app";
    useContainerStore().containers = [newRunning()];
    await open("old");
    expect(at()).toBe("/app/homelab/app");
  });

  test("a link from outside goes to the app even when this Dozzle remembers the removal", async () => {
    savedApps.old = "host/app";
    const store = useContainerStore();
    store.containers = [newRunning()];
    store.removedContainers = [gone("old")];
    await open("old");
    expect(at()).toBe("/app/homelab/app");
  });

  test("a lookup that fails leaves the page as it was", async () => {
    await open("old");
    expect(at()).toBe("/container/old");
    expect(shown()).toBe("not-found");
  });
});

const gone = (id: string, name = "app"): RemovedContainer => ({
  id,
  name,
  host: "host",
  image: "app:1",
  exitCode: 137,
  finishedAt: minutesAgo(2).toISOString(),
  removedAt: minutesAgo(1).toISOString(),
});

// What the page renders: the live view, the removed view (and in which mode), or NotFound.
function shown() {
  if (wrapper.findComponent({ name: "ContainerLog" }).exists()) return "live";
  const removed = wrapper.findComponent({ name: "RemovedContainerLog" });
  if (removed.exists()) return removed.props("cloud") ? "removed-cloud" : "removed-local";
  if (wrapper.findComponent({ name: "NotFound" }).exists()) return "not-found";
  return "nothing";
}

describe("container page decision order", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    cloudAvailable.value = false;
  });

  test("a removed container opens the Cloud view when Cloud is configured", async () => {
    cloudAvailable.value = true;
    useContainerStore().removedContainers = [gone("old")];
    await open("old");
    expect(shown()).toBe("removed-cloud");
  });

  test("Cloud is asked about an id this Dozzle never saw, and NotFound shows if it has nothing", async () => {
    cloudAvailable.value = true;
    await open("nobody");
    expect(shown()).toBe("removed-cloud");

    wrapper.findComponent({ name: "RemovedContainerLog" }).vm.$emit("loaded", false);
    await flushPromises();
    expect(shown()).toBe("not-found");
  });

  test("a known removed container with no lines in Cloud keeps the removed view for its empty state", async () => {
    cloudAvailable.value = true;
    useContainerStore().removedContainers = [gone("old")];
    await open("old");

    wrapper.findComponent({ name: "RemovedContainerLog" }).vm.$emit("loaded", false);
    await flushPromises();
    expect(shown()).toBe("removed-cloud");
  });

  test("without Cloud, a container known locally gets the local line", async () => {
    useContainerStore().removedContainers = [gone("old")];
    await open("old");
    expect(shown()).toBe("removed-local");
  });

  test("without Cloud, an unknown id is NotFound and Cloud is never mounted", async () => {
    await open("nobody");
    expect(shown()).toBe("not-found");
  });

  test("nothing is decided before the store is ready", async () => {
    cloudAvailable.value = true;
    useContainerStore().ready = false;
    await open("nobody");
    expect(shown()).toBe("nothing");
  });
});
