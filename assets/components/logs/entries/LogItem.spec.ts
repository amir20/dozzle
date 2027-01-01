/** @vitest-environment jsdom */
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { describe, expect, test, vi } from "vitest";
import { reactive, type Ref } from "vue";
import { Container } from "@/models/Container";
import { SimpleLogEntry } from "@/models/LogEntry";
import { allLevels, loggingContextKey } from "@/composable/logs/logContext";
import { useContainerStore } from "@/stores/container";
import LogItem from "./LogItem.vue";
import { containerFixture } from "@/testing/containerFixture";

vi.mock("@/stores/config", () => ({
  default: { base: "", hosts: [{ id: "host", name: "test host" }] },
  withBase: (path: string) => path,
}));

vi.mock("@/stores/container", async () => {
  const { defineStore } = await import("pinia");
  const { shallowRef, computed } = await import("vue");
  return {
    useContainerStore: defineStore("log-item-test-containers", () => {
      const containers = shallowRef<Container[]>([]);
      const currentContainer = (id: Ref<string>) => computed(() => containers.value.find((c) => c.id === id.value));
      const removedById = (id: Ref<string>) =>
        computed(() => (id.value === "gone" ? { id: "gone", name: "myapp-web-1", image: "nginx:1.2" } : undefined));
      return { containers, currentContainer, removedById };
    }),
  };
});

function mountItem(containerID: string, namePrefix = "", swapping = new Map<string, string>(), oneApp = false) {
  setActivePinia(createPinia());
  const store = useContainerStore();
  store.containers = [
    containerFixture({ id: "known", image: "nginx", name: "myapp-web-1", command: "", host: "host" }),
  ];
  const entry = new SimpleLogEntry("hello", containerID, 1, new Date(), "info", "stdout", "hello");
  return mount(LogItem, {
    props: { logEntry: entry },
    global: {
      stubs: { LogActions: true, LogDate: true, LogStd: true },
      provide: {
        [loggingContextKey as symbol]: reactive({
          streamConfig: { stdout: true, stderr: true },
          containers: [],
          loadingMore: false,
          hasComplexLogs: false,
          levels: new Set(allLevels),
          showContainerName: true,
          showHostname: true,
          namePrefix,
          oneApp,
          swapping,
          historical: false,
          caughtUp: true,
        }),
      },
    },
  });
}

describe("<LogItem />", () => {
  test.each(["pointerenter", "focusin"])("draws the menu of a row only from its first %s", async (event) => {
    const item = mountItem("known");
    const menu = () => item.findComponent({ name: "LogActions" }).props("menu");
    expect(menu()).toBe(false);
    await item.trigger(event);
    expect(menu()).toBe(true);
  });

  test("names the container and host a line came from", () => {
    const text = mountItem("known").text();
    expect(text).toContain("myapp-web-1");
    expect(text).toContain("test host");
  });

  test("drops the prefix the view's containers share, keeping the full name as a tooltip", () => {
    const tag = mountItem("known", "myapp-").find("[title]");
    expect(tag.text()).toBe("web-1");
    expect(tag.attributes("title")).toBe("myapp-web-1");
  });

  test("names the version while an update swaps containers of one name", () => {
    const tag = (before: string) => mountItem("known", "", new Map([["myapp-web-1", before]])).find("[title]");
    expect(tag("").text()).toBe("latest");
    expect(tag("web-1 ").text()).toBe("web-1 latest");
  });

  test("names the version in the log of one app, where the names are all the same one", () => {
    const tag = mountItem("known", "", undefined, true).find("[title]");
    expect(tag.text()).toBe("latest");
    expect(tag.attributes("title")).toBe("myapp-web-1");
    expect(mountItem("gone", "", undefined, true).text()).toContain("1.2");
  });

  // An update replaces a container under a new id while the lines it already
  // wrote stay in a host or merged view.
  test("renders a line whose container is gone, labelled by its id", () => {
    expect(mountItem("replaced123").text()).toContain("replaced123");
  });
});
