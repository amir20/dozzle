/**
 * @vitest-environment jsdom
 */
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import config from "@/stores/config";
import type { Dispatcher } from "@/types/notifications";
import CloudDestinationForm from "./CloudDestinationForm.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [], enableCloud: true, canLinkCloud: true },
  withBase: (p: string) => p,
}));

afterEach(() => vi.unstubAllGlobals());

test.each([
  [true, "cloud.relink-instance"],
  [false, "button.retry"],
])("a refused key, for someone who can link: %s", async (canLinkCloud, button) => {
  Object.assign(config, { canLinkCloud });
  useCloudConfig().cloudConfig.value = { prefix: "x", linked: true, streamLogs: true };
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response("", { status: 401 })),
  );
  const wrapper = mount(CloudDestinationForm, {
    props: { destination: { id: 1, name: "Cloud", type: "cloud", prefix: "x" } as Dispatcher },
    global: { plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })] },
  });
  await flushPromises();
  const text = wrapper.text();
  expect(["cloud.relink-instance", "button.retry"].filter((b) => text.includes(b))).toEqual([button]);
});
