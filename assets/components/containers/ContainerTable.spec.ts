/**
 * @vitest-environment jsdom
 */
import { createTestingPinia } from "@pinia/testing";
import { mount } from "@vue/test-utils";
import { computed, defineComponent, ref } from "vue";
import { createI18n } from "vue-i18n";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { containerFixture } from "@/testing/containerFixture";
import EventSource from "@/testing/eventSourceMock";
import type { Container } from "@/models/Container";
import type { ContainerState } from "@/types/Container";
import { groupApps } from "@/models/appKey";
import type { Host } from "@/stores/hosts";
import ContainerTable from "./ContainerTable.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", mode: "server", hosts: [] },
  withBase: (path: string) => path,
}));

vi.mock("@/stores/hosts", async () => {
  const { ref } = await import("vue");
  const hosts = ref<Record<string, Host>>({});
  return {
    useHosts: () => ({ hosts }),
    __setHosts: (next: Record<string, Host>) => {
      hosts.value = next;
    },
  };
});

async function setHosts(next: Record<string, Host>) {
  const { __setHosts } = (await import("@/stores/hosts")) as unknown as {
    __setHosts: (hosts: Record<string, Host>) => void;
  };
  __setHosts(next);
}

function makeHost(id: string, name = id): Host {
  return { id, name, nCPU: 4, memTotal: 1024 } as unknown as Host;
}

function makeContainers(host: string, prefix: string, count: number): Container[] {
  return Array.from({ length: count }, (_, i) =>
    containerFixture({
      id: `${host}-${i}`,
      name: `${prefix}-${i + 1}`,
      host,
      created: new Date(1_700_000_000_000 + i * 1000),
    }),
  );
}

function mountTable(initialContainers: Container[], ready = true) {
  const containersRef = ref(initialContainers);
  const HostWrapper = defineComponent({
    components: { ContainerTable },
    setup: () => ({
      apps: computed(() => groupApps(containersRef.value as Container[], { hostName: (id) => id, stopped: true })),
    }),
    template: `<ContainerTable :apps="apps" />`,
  });

  const wrapper = mount(HostWrapper, {
    global: {
      plugins: [
        createTestingPinia({
          createSpy: vi.fn,
          initialState: {
            container: { ready },
          },
        }),
        createI18n({
          legacy: false,
          locale: "en",
          missingWarn: false,
          fallbackWarn: false,
          messages: { en: { "app-trouble": { failed: "Exit code {code}", unhealthy: "Unhealthy" } } },
        }),
      ],
      stubs: {
        RouterLink: { template: "<a><slot /></a>" },
        AlertDot: true,
        ContainerIcon: true,
        ContainerUpdateDot: true,
        ContainerUptime: true,
        ContainerStatCell: true,
        ContainerRateCell: true,
        RelativeTime: true,
        DropdownMenu: true,
        "mdi:arrow-up": true,
      },
    },
  });

  const rowNames = () => wrapper.findAll("tbody tr").map((tr) => tr.find("a").text().trim());

  return { wrapper, containersRef, rowNames };
}

test("the placeholder rows are only for when there is nothing to show yet", () => {
  global.EventSource = EventSource;
  expect(mountTable([], false).wrapper.findAll("tbody tr[role=status]")).toHaveLength(5);
  const { wrapper, rowNames } = mountTable(makeContainers("host-a", "alpha", 2), false);
  expect(wrapper.find("tbody tr[role=status]").exists()).toBe(false);
  expect(rowNames()).toHaveLength(2);
});

describe("<ContainerTable /> pagination", () => {
  beforeEach(async () => {
    global.EventSource = EventSource;
    localStorage.clear();
    await setHosts({
      "host-a": makeHost("host-a", "Host A"),
      "host-b": makeHost("host-b", "Host B"),
    });
  });

  test("resets to page 1 when switching host from a later page", async () => {
    const { wrapper, rowNames } = mountTable([
      ...makeContainers("host-a", "alpha", 10),
      ...makeContainers("host-b", "beta", 10),
    ]);

    expect(rowNames()).toHaveLength(15);
    await wrapper.get('nav input[type="radio"][aria-label="2"]').setValue(true);
    expect(rowNames()).toHaveLength(5);

    await wrapper.get('input[role="tab"][aria-label="Host A"]').setValue(true);
    expect(rowNames()).toHaveLength(10);
    expect(rowNames().every((name) => name.startsWith("alpha-"))).toBe(true);
    wrapper.unmount();
  });

  test("resets to page 1 when switching to a host that also has multiple pages", async () => {
    const { wrapper, rowNames } = mountTable([
      ...makeContainers("host-a", "alpha", 20),
      ...makeContainers("host-b", "beta", 10),
    ]);

    await wrapper.get('nav input[type="radio"][aria-label="2"]').setValue(true);
    expect(rowNames()).toHaveLength(15);

    await wrapper.get('input[role="tab"][aria-label="Host A"]').setValue(true);
    // Page 1 of Host A has 15 rows (page 2 would only have 5).
    expect(rowNames()).toHaveLength(15);
    expect((wrapper.get('nav input[type="radio"][aria-label="1"]').element as HTMLInputElement).checked).toBe(true);
    wrapper.unmount();
  });

  test("clamps currentPage to the last valid page when the container list shrinks", async () => {
    await setHosts({ "host-a": makeHost("host-a", "Host A") });
    const { wrapper, containersRef, rowNames } = mountTable(makeContainers("host-a", "alpha", 35));

    await wrapper.get('nav input[type="radio"][aria-label="3"]').setValue(true);
    expect(rowNames()).toHaveLength(5);

    containersRef.value = makeContainers("host-a", "alpha", 20);
    await wrapper.vm.$nextTick();
    expect(rowNames()).toHaveLength(5);
    expect((wrapper.get('nav input[type="radio"][aria-label="2"]').element as HTMLInputElement).checked).toBe(true);

    containersRef.value = makeContainers("host-a", "alpha", 10);
    await wrapper.vm.$nextTick();
    expect(rowNames()).toHaveLength(10);
    wrapper.unmount();
  });

  test("recovers to page 1 if the container list becomes empty and later repopulates", async () => {
    await setHosts({ "host-a": makeHost("host-a", "Host A") });
    const { wrapper, containersRef, rowNames } = mountTable(makeContainers("host-a", "alpha", 20));

    await wrapper.get('nav input[type="radio"][aria-label="2"]').setValue(true);
    expect(rowNames()).toHaveLength(5);

    containersRef.value = [];
    await wrapper.vm.$nextTick();
    expect(rowNames()).toHaveLength(0);

    containersRef.value = makeContainers("host-a", "alpha", 5);
    await wrapper.vm.$nextTick();
    expect(rowNames()).toHaveLength(5);
    wrapper.unmount();
  });
});

describe("<ContainerTable /> apps", () => {
  beforeEach(async () => {
    global.EventSource = EventSource;
    localStorage.clear();
    await setHosts({ "host-a": makeHost("host-a", "Host A") });
  });

  const service = (project: string, name: string, copies: number, init = {}) =>
    Array.from({ length: copies }, (_, i) =>
      containerFixture({
        id: `${project}-${name}-${i}`,
        name: `${project}-${name}-${i + 1}`,
        host: "host-a",
        labels: { "com.docker.compose.project": project, "com.docker.compose.service": name },
        created: new Date(1_700_000_000_000),
        ...(i === 0 ? init : {}),
      }),
    );
  const text = (el: { text: () => string }) => el.text().replace(/\s+/g, " ");

  test("copies share a row, and the project is named only where two apps share a name", () => {
    const { wrapper, rowNames } = mountTable([
      ...service("shop", "web", 3),
      ...service("blog", "web", 2),
      ...service("shop", "db", 2),
      ...service("shop", "cache", 1),
    ]);
    expect(rowNames().sort()).toEqual(["db×2", "shop-cache-1", "web×2", "web×3"]);
    expect(
      wrapper
        .findAll("[data-testid=where]")
        .map((w) => w.text())
        .sort(),
    ).toEqual(["blog", "shop"]);
    wrapper.unmount();
  });

  test("two rows that read the same are told apart, whatever their apps are called", () => {
    const { wrapper, rowNames } = mountTable([
      ...service("shop", "db", 1, { name: "postgres" }),
      ...service("blog", "data", 1, { name: "postgres" }),
    ]);
    expect(rowNames()).toEqual(["postgres", "postgres"]);
    expect(
      wrapper
        .findAll("[data-testid=where]")
        .map((w) => w.text())
        .sort(),
    ).toEqual(["blog", "shop"]);
    wrapper.unmount();
  });

  test("starts on what needs attention, and a third click on a header goes back to it", async () => {
    const { wrapper, rowNames } = mountTable([
      ...service("a", "one", 1),
      ...service("b", "two", 2, { health: "unhealthy" }),
      ...service("c", "three", 1, { state: "exited", exitCode: 0 }),
      ...service("d", "four", 1, { state: "exited", exitCode: 2 }),
    ]);
    const first = ["two×2", "d-four-1", "a-one-1", "c-three-1"];
    expect(rowNames()).toEqual(first);
    expect(wrapper.findAll("[data-testid=trouble]").map(text)).toEqual(["1/2 Unhealthy", "Exit code 2"]);

    const name = wrapper.get("thead th");
    await name.trigger("click");
    expect(rowNames()).toEqual(["a-one-1", "c-three-1", "d-four-1", "two×2"]);
    await name.trigger("click");
    expect(rowNames()).toEqual(["two×2", "d-four-1", "c-three-1", "a-one-1"]);
    await name.trigger("click");
    expect(rowNames()).toEqual(first);
    wrapper.unmount();
  });

  test("a row follows its app when a copy is replaced, without waiting for the next sort", async () => {
    const { wrapper, containersRef, rowNames } = mountTable(service("shop", "web", 1));
    containersRef.value = service("shop", "web", 2);
    await wrapper.vm.$nextTick();
    expect(rowNames()).toEqual(["web×2"]);
    wrapper.unmount();
  });

  test("an app in a crash loop keeps its place and its mark while it runs for a moment", async () => {
    const looping = (state: ContainerState) => [
      ...service("a", "one", 1, { created: new Date(1_800_000_000_000) }),
      ...service("b", "two", 1, { state, startedAt: new Date() }),
    ];
    const { wrapper, containersRef, rowNames } = mountTable(looping("restarting"));
    expect(rowNames()).toEqual(["b-two-1", "a-one-1"]);
    containersRef.value = looping("running");
    await wrapper.vm.$nextTick();
    expect(rowNames()).toEqual(["b-two-1", "a-one-1"]);
    expect(wrapper.findAll("[data-testid=trouble]")).toHaveLength(1);
    wrapper.unmount();
  });

  test("a volume the copies share counts once", async () => {
    const volumes = [{ name: "data", destination: "/data", size: 2048, links: 2 }];
    const copies = service("shop", "web", 2);
    for (const c of copies) Object.assign(c, { volumes, sizeRw: 512 });
    const { wrapper } = mountTable(copies);
    expect(wrapper.get("tbody td:last-child").text()).toBe("3 KB");
    wrapper.unmount();
  });
});
