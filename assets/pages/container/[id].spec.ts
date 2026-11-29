/** @vitest-environment jsdom */
import { flushPromises, mount, type VueWrapper } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import { createMemoryHistory, createRouter, type Router } from "vue-router";
import { Container } from "@/models/Container";
import type { ContainerState } from "@/types/Container";
import { useContainerStore } from "@/stores/container";
import { settings } from "@/stores/settings";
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
  return {
    useContainerStore: defineStore("container-page-test", () => {
      const containers = shallowRef<Container[]>([]);
      const ready = ref(true);
      const removedContainers = shallowRef<RemovedContainer[]>([]);
      const currentContainer = (id: Ref<string>) => computed(() => containers.value.find((c) => c.id === id.value));
      const removedById = (id: Ref<string>) => computed(() => removedContainers.value.find((c) => c.id === id.value));
      return { containers, ready, currentContainer, removedContainers, removedById };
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

// "old" was recreated a minute ago and "new" replaced it.
const oldRunning = () => container("old", "running", minutesAgo(10), new Date(0));
const oldStopped = () => container("old", "exited", minutesAgo(10), minutesAgo(1));
const newRunning = () => container("new", "running", minutesAgo(1), new Date(0));

let router: Router;
let wrapper: VueWrapper;

async function open(id: string) {
  wrapper?.unmount();
  router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: "/container/:id", name: "/container/[id]", component: ContainerPage }],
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

const currentId = () => (router.currentRoute.value.params as { id?: string }).id;

describe("container page redirect", () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    settings.value.automaticRedirect = "instant";
  });

  test("stays on a container that was already stopped when opened", async () => {
    useContainerStore().containers = [oldStopped(), newRunning()];
    await open("old");
    expect(currentId()).toBe("old");
  });

  test("follows a watched container to its replacement", async () => {
    const store = useContainerStore();
    store.containers = [oldRunning()];
    await open("old");

    store.containers = [oldStopped(), newRunning()];
    await flushPromises();
    expect(currentId()).toBe("new");
  });

  test("follows a container an update renamed out of the way", async () => {
    const store = useContainerStore();
    store.containers = [oldRunning()];
    await open("old");

    const renamed = oldStopped();
    renamed.name = "app-dozzle-old-0123456789ab";
    store.containers = [renamed, newRunning()];
    await flushPromises();
    expect(currentId()).toBe("new");
  });

  test("switching from the running replacement to the stopped original stays put", async () => {
    useContainerStore().containers = [oldStopped(), newRunning()];
    await open("new");

    await router.push({ name: "/container/[id]", params: { id: "old" } });
    await flushPromises();
    expect(currentId()).toBe("old");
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
    settings.value.automaticRedirect = "instant";
    cloudAvailable.value = false;
  });

  test("a live container is the live view, even with Cloud and a record of the same id", async () => {
    cloudAvailable.value = true;
    const store = useContainerStore();
    store.containers = [oldRunning()];
    store.removedContainers = [gone("old")];
    await open("old");
    expect(shown()).toBe("live");
  });

  test("a recreated container follows its successor rather than showing the removed view", async () => {
    cloudAvailable.value = true;
    const store = useContainerStore();
    store.containers = [oldRunning()];
    await open("old");

    // destroy marks the container on screen, then the next list drops it for its successor
    store.containers = [container("old", "deleted", minutesAgo(10), minutesAgo(1))];
    await flushPromises();
    store.containers = [newRunning()];
    store.removedContainers = [gone("old")];
    await flushPromises();
    expect(currentId()).toBe("new");
  });

  test("with a delayed redirect the removed view stays while the jump is only offered", async () => {
    settings.value.automaticRedirect = "delayed";
    cloudAvailable.value = true;
    const store = useContainerStore();
    store.containers = [oldRunning()];
    await open("old");

    store.containers = [container("old", "deleted", minutesAgo(10), minutesAgo(1))];
    await flushPromises();
    store.containers = [newRunning()];
    store.removedContainers = [gone("old")];
    await flushPromises();
    expect(currentId()).toBe("old");
    expect(shown()).toBe("removed-cloud");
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
