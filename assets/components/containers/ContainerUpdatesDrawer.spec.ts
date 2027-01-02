/**
 * @vitest-environment jsdom
 */
import { mount } from "@vue/test-utils";
import { describe, expect, test, vi } from "vitest";
import { type Ref, ref } from "vue";
import { createI18n } from "vue-i18n";
import type { Container } from "@/models/Container";
import { containerFixture } from "@/testing/containerFixture";

vi.mock("@/stores/config", () => ({
  default: { base: "", mode: "server", hosts: [], enableUpdates: true, imageCheckMode: "off" },
  withBase: (path: string) => path,
}));

vi.mock("@/stores/hosts", async () => {
  const { ref } = await import("vue");
  const hosts = ref({
    local: { id: "local", name: "web-1" },
    remote: { id: "remote", name: "web-2" },
  });
  return { useHosts: () => ({ hosts }) };
});

const containers = ref<Container[]>([]);
vi.mock("@/stores/container", () => ({ useContainerStore: () => ({}) }));
vi.mock("pinia", async (orig) => ({
  ...(await orig<typeof import("pinia")>()),
  storeToRefs: () => ({ containers }),
}));

vi.mock("@/composable/containers/imageUpdate", () => ({
  useImageUpdates: () => ({
    checkAll: vi.fn(),
    checking: ref(false),
    hasUpdate: () => true,
    isSelf: () => false,
    resultFor: () => undefined,
  }),
}));

vi.mock("@/composable/setup/setup", () => ({
  useSetup: () => ({ status: ref({}), fetchStatus: vi.fn() }),
}));

vi.mock("@/composable/containers/bulkUpdate", async (orig) => {
  const actual = await orig<typeof import("@/composable/containers/bulkUpdate")>();
  const { ref, computed } = await import("vue");
  const job = ref<object | null>({
    trigger: "manual",
    startedAt: "2026-01-01T00:00:00Z",
    running: true,
    items: [
      { host: "local", id: "a", name: "api", image: "api:latest", status: "done" },
      { host: "remote", id: "b", name: "api", image: "api:latest", status: "error", error: "boom" },
    ],
  });
  return {
    ...actual,
    useBulkUpdate: () => ({ job, running: computed(() => !!job.value), start: vi.fn(), hold: () => () => {} }),
  };
});

import { useBulkUpdate } from "@/composable/containers/bulkUpdate";
import ContainerUpdatesDrawer from "./ContainerUpdatesDrawer.vue";

const i18n = createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false, messages: { en: {} } });

const render = (focus?: string) =>
  mount(ContainerUpdatesDrawer, {
    props: { focus },
    global: {
      plugins: [i18n],
      stubs: { InlineNotice: true, KeyShortcut: true, RouterLink: true, ContainerIcon: true },
    },
  });

describe("<ContainerUpdatesDrawer />", () => {
  test("names each row's host while an update runs", () => {
    const wrapper = render();
    const text = wrapper.text();
    expect(text).toContain("web-1");
    expect(text).toContain("web-2");
  });

  test.each([
    ["every app when opened for all", undefined, ["db", "web-1", "web-2"]],
    ["only the app it was opened for", "web-1", ["web-1", "web-2"]],
  ])("selects %s", (_, focus, expected) => {
    Element.prototype.scrollIntoView = vi.fn();
    (useBulkUpdate().job as Ref<unknown>).value = null;
    const labels = { "com.docker.compose.project": "shop", "com.docker.compose.service": "web" };
    containers.value = [
      containerFixture({ id: "db", name: "db" }),
      containerFixture({ id: "web-1", name: "shop-web-1", labels }),
      containerFixture({ id: "web-2", name: "shop-web-2", labels }),
    ];
    const boxes = render(focus).findAll<HTMLInputElement>("input[type=checkbox]");
    expect(boxes).toHaveLength(3);
    expect(boxes.filter((b) => b.element.checked).map((b) => b.element.value)).toEqual(expected);
  });
});
