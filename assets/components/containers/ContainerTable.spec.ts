/**
 * @vitest-environment jsdom
 */
import { createTestingPinia } from "@pinia/testing";
import { mount } from "@vue/test-utils";
import { defineComponent, ref } from "vue";
import { createI18n } from "vue-i18n";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { containerFixture } from "@/testing/containerFixture";
import EventSource from "@/testing/eventSourceMock";
import type { Container } from "@/models/Container";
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

function mountTable(initialContainers: Container[]) {
  const containersRef = ref(initialContainers);
  const HostWrapper = defineComponent({
    components: { ContainerTable },
    setup: () => ({ containers: containersRef }),
    template: `<ContainerTable :containers="containers" />`,
  });

  const wrapper = mount(HostWrapper, {
    global: {
      plugins: [
        createTestingPinia({
          createSpy: vi.fn,
          initialState: {
            container: { ready: true },
          },
        }),
        createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false }),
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
