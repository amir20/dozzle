/**
 * @vitest-environment jsdom
 */
import { mount } from "@vue/test-utils";
import { expect, test, vi } from "vitest";
import { nextTick, ref } from "vue";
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
const release = vi.fn();
const hold = vi.fn(() => release);
vi.mock("@/composable/containers/bulkUpdate", () => ({ useBulkUpdate: () => ({ running: ref(false), hold }) }));

const mountButton = () =>
  mount(ContainerUpdatesButton, {
    props: { all: true },
    global: { plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })] },
  });

test.each([
  ["updates.update-all", {}],
  ["toolbar.show-all", { "dev.dozzle.update": "check" }],
])("reads %s when the waiting container is labelled %o", (label, labels) => {
  containers.value = [containerFixture({ labels: labels as Record<string, string> })];
  const wrapper = mountButton();
  expect(wrapper.text()).toBe(label);
  wrapper.unmount();
});

test("holds the updates stream only while its tab is in sight", async () => {
  const show = async (state: DocumentVisibilityState) => {
    Object.defineProperty(document, "visibilityState", { value: state, configurable: true });
    document.dispatchEvent(new Event("visibilitychange"));
    await nextTick();
  };
  vi.clearAllMocks();
  const wrapper = mountButton();
  const calls = () => [hold.mock.calls.length, release.mock.calls.length];
  expect(calls()).toEqual([1, 0]);
  await show("hidden");
  expect(calls()).toEqual([1, 1]);
  await show("visible");
  expect(calls()).toEqual([2, 1]);
  wrapper.unmount();
  expect(calls()).toEqual([2, 2]);
});
