/**
 * @vitest-environment jsdom
 */
import { mount } from "@vue/test-utils";
import { expect, test, vi } from "vitest";
import { ref } from "vue";
import { createI18n } from "vue-i18n";
import { containerFixture } from "@/testing/containerFixture";
import ContainerUpdatesButton from "./ContainerUpdatesButton.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", mode: "server", hosts: [], enableUpdates: true, imageCheckMode: "automatic" },
  withBase: (p: string) => p,
}));
const containers = ref([containerFixture()]);
vi.mock("@/stores/container", () => ({ useContainerStore: () => ({ containers }) }));
vi.mock("pinia", async (original) => ({ ...(await original<object>()), storeToRefs: (store: object) => store }));
vi.mock("@/composable/containers/imageUpdate", async (original) => ({
  ...(await original<object>()),
  useImageUpdates: () => ({ checkAll: vi.fn(), checking: ref(false), hasUpdate: () => true }),
}));
vi.mock("@/composable/containers/bulkUpdate", () => ({
  useBulkUpdate: () => ({ running: ref(false), hold: () => () => {} }),
}));

test.each([
  ["updates.update-all", {}],
  ["toolbar.show-all", { "dev.dozzle.update": "check" }],
])("reads %s when the waiting container is labelled %o", (label, labels) => {
  containers.value = [containerFixture({ labels: labels as Record<string, string> })];
  const wrapper = mount(ContainerUpdatesButton, {
    props: { all: true },
    global: { plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })] },
  });
  expect(wrapper.text()).toBe(label);
});
