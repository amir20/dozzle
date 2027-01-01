/** @vitest-environment jsdom */
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { describe, expect, test, vi } from "vitest";
import { computed, defineComponent, h, nextTick, provide, ref, shallowRef, Suspense, type Ref } from "vue";
import { createI18n } from "vue-i18n";
import { Container } from "@/models/Container";
import { ComplexLogEntry } from "@/models/LogEntry";
import { drawerContext } from "@/composable/app/drawer";
import { useContainerStore } from "@/stores/container";
import ComplexLogItem from "@/components/logs/entries/ComplexLogItem.vue";
import LogDetails from "@/components/logs/entries/LogDetails.vue";
import type { App } from "@/models/appKey";
import { appPageKey, type AppPage } from "@/composable/logs/appPage";
import AppLog from "./AppLog.vue";
import { containerFixture } from "@/testing/containerFixture";
import config from "@/stores/config";

vi.mock("@/stores/config", () => ({
  default: { base: "", mode: "swarm", hosts: [{ id: "host", name: "test host" }] },
  withBase: (path: string) => path,
}));

vi.mock("@/stores/container", async () => {
  const { defineStore } = await import("pinia");
  const { shallowRef, computed } = await import("vue");
  return {
    useContainerStore: defineStore("service-log-test-containers", () => {
      const containers = shallowRef<Container[]>([]);
      const findContainerById = (id: string) => containers.value.find((container) => container.id === id);
      const currentContainer = (id: Ref<string>) => computed(() => findContainerById(id.value));
      return { containers, findContainerById, currentContainer };
    }),
  };
});

function container(id: string, image: string, command: string) {
  return containerFixture({
    id,
    image,
    name: id,
    command,
    host: "host",
    labels: { "com.docker.swarm.service.name": "service" },
  });
}

function entry(id: string, sequence: number) {
  const payload = { message: id, secret: "hidden candidate", nested: { debug: "details" } };
  return new ComplexLogEntry(payload, id, sequence, new Date(), "info", "stdout", JSON.stringify(payload));
}

describe("header of an app with several copies", () => {
  const header = (copies: Container[]) => {
    const app = { key: "swarm/service", name: "service", copies, all: copies } as App;
    return mount(AppLog, {
      props: { app },
      global: {
        plugins: [
          createPinia(),
          createI18n({ legacy: false, locale: "en", messages: { en: {} }, missingWarn: false, fallbackWarn: false }),
        ],
        provide: { [appPageKey as symbol]: { past: ref([]), hiddenIds: ref(new Set()) } },
        stubs: {
          ScrollableView: { template: "<section><slot name='header' /></section>" },
          AppMenu: { template: "<div><slot /></div>" },
          MultiContainerStat: true,
          LogFilterMenu: true,
          MultiContainerActionToolbar: true,
          GoToTimeDialog: true,
          LogVolumeStrip: true,
        },
      },
    });
  };
  const find = (copies: Container[], id: string) => header(copies).find(`[data-testid="${id}"]`);

  test("names the version every copy runs, or the two of an update under way", () => {
    expect(find([container("a", "app:1", ""), container("b", "app:1", "")], "version").text()).toBe("1");
    expect(find([container("a", "app:1", ""), container("b", "app:2", "")], "version").text()).toBe("1 → 2");
    const three = [container("a", "app:1", ""), container("b", "app:2", ""), container("c", "app:3", "")];
    expect(find(three, "version").exists()).toBe(false);
  });

  test("says what is wrong, and nothing when all is well", () => {
    const [a, b] = [container("a", "app:1", ""), container("b", "app:1", "")];
    expect(find([a, b], "trouble").exists()).toBe(false);
    b.health = "unhealthy";
    expect(find([a, b], "trouble").text()).toBe("1/2 app-trouble.unhealthy");
  });

  test("marks an update until it is skipped", async () => {
    Object.assign(config, { imageCheckMode: "automatic", enableActions: true, enableUpdates: true });
    vi.stubGlobal("fetch", async () => Response.json({ status: "update-available", remoteDigest: "sha256:a" }));
    const copies = [container("a", "app:1", ""), container("b", "app:1", "")];
    const wrapper = header(copies);
    const { check, dismiss } = useImageUpdates();
    await Promise.all(copies.map((c) => check(c)));
    expect(wrapper.find(".update-dot").exists()).toBe(true);
    dismiss(copies[0]);
    await nextTick();
    expect(wrapper.find(".update-dot").exists()).toBe(false);
    vi.unstubAllGlobals();
  });
});

describe("field settings of an app with several copies", () => {
  test("applies drawer toggles per source and preserves shared replica settings", async () => {
    const pinia = createPinia();
    setActivePinia(pinia);
    const store = useContainerStore();
    store.containers = [
      container("a", "fixture/shared:1", "/app"),
      container("b", "fixture/shared:2", "/app"),
      container("c", "fixture/other:1", "/other"),
    ];
    const messages = shallowRef([entry("a", 1), entry("b", 2), entry("c", 3)]);
    const selected = shallowRef<ComplexLogEntry | null>(null);
    const app = computed(
      () => ({ key: "swarm/service", name: "service", copies: store.containers, all: store.containers }) as App,
    );
    const Root = defineComponent({
      setup() {
        provide(appPageKey, { past: ref([]), hiddenIds: ref(new Set()) } as unknown as AppPage);
        provide(drawerContext, (_component, props) => {
          selected.value = props.entry;
        });
        return () =>
          h("div", [
            h(AppLog, { app: app.value }),
            h(Suspense, null, {
              default: () =>
                selected.value ? h(LogDetails, { entry: selected.value, key: selected.value.id }) : h("div"),
            }),
          ]);
      },
    });
    const wrapper = mount(Root, {
      global: {
        plugins: [
          pinia,
          createI18n({ legacy: false, locale: "en", messages: { en: {} }, missingWarn: false, fallbackWarn: false }),
        ],
        stubs: {
          ScrollableView: { template: "<section><slot /></section>" },
          EventSource: defineComponent({
            props: ["streamSource", "entity"],
            setup(_props, { slots }) {
              return () => slots.default?.({ messages: messages.value });
            },
          }),
          LogList: defineComponent({
            props: ["messages"],
            setup(props) {
              return () =>
                h(
                  "section",
                  { "data-testid": "service-lines" },
                  props.messages.map((log: ComplexLogEntry) =>
                    h("article", { "data-container": log.containerID, key: log.id }, [
                      h(ComplexLogItem, { logEntry: log }),
                    ]),
                  ),
                );
            },
          }),
          LogItem: { template: "<div><slot /></div>" },
          LogLevel: true,
          DateTime: true,
          RelativeTime: true,
          JsonFormatted: true,
        },
      },
    });
    const line = (id: string) => wrapper.find(`[data-container="${id}"]`);
    const toggle = async (id: string, key: string) => {
      await line(id).find(".cursor-pointer").trigger("click");
      await flushPromises();
      await vi.waitFor(() => expect(wrapper.find("tbody .field-row").exists()).toBe(true));
      const row = wrapper.findAll("tbody .field-row").find((row) => row.find("td span").text() === key);
      expect(row, `field ${key}`).toBeDefined();
      await row!.find("td:last-child button").trigger("click");
      await nextTick();
    };
    try {
      expect(line("c").text()).toContain("secret=");
      await toggle("c", "secret");
      expect(line("c").text()).not.toContain("secret=");
      expect(line("a").text()).toContain("secret=");
      expect(line("b").text()).toContain("secret=");

      await toggle("a", "nested.debug");
      expect(line("a").text()).not.toContain("nested.debug=");
      expect(line("b").text()).not.toContain("nested.debug=");
      expect(line("c").text()).toContain("nested.debug=");
      expect(line("c").text()).not.toContain("secret=");

      messages.value = [...messages.value, entry("b", 4)];
      await nextTick();
      expect(wrapper.findAll('[data-container="b"]')).toHaveLength(2);
      for (const row of wrapper.findAll('[data-container="b"]')) {
        expect(row.text()).not.toContain("nested.debug=");
      }

      messages.value = [...messages.value, entry("missing", 5)];
      await nextTick();
      expect(line("missing").text()).toContain("secret=");
      store.containers = [...store.containers, container("missing", "fixture/other:2", "/other")];
      await nextTick();
      expect(line("missing").text()).not.toContain("secret=");
    } finally {
      wrapper.unmount();
    }
  });
});

test("the copies of a service that runs on every node go by their host", () => {
  const pinia = createPinia();
  setActivePinia(pinia);
  const tags = (...copies: [name: string, host: string][]) => {
    const all = copies.map(([name, host], i) => containerFixture({ id: `${i}`, name, host }));
    const wrapper = mount(AppLog, {
      props: { app: { key: "swarm/agent", name: "agent", copies: all, all } as App },
      global: {
        plugins: [
          pinia,
          createI18n({ legacy: false, locale: "en", messages: { en: {} }, missingWarn: false, fallbackWarn: false }),
        ],
        provide: { [appPageKey as symbol]: { past: ref([]), hiddenIds: ref(new Set()) } },
        stubs: {
          ScrollableView: { template: "<section><slot /></section>" },
          ViewerWithSource: defineComponent(() => {
            const { showContainerName, showHostname } = useLoggingContext();
            return () => h("p", `name ${showContainerName.value}, host ${showHostname.value}`);
          }),
        },
      },
    });
    return wrapper.text();
  };
  expect(tags(["agent", "h1"], ["agent", "h2"])).toBe("name false, host true");
  expect(tags(["web.1", "h1"], ["web.2", "h2"])).toBe("name true, host false");
});
