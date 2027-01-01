/**
 * @vitest-environment jsdom
 */
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import config from "@/stores/config";
import type { CloudConfig } from "@/types/notifications";
import DestinationForm from "./DestinationForm.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [], enableCloud: true, canLinkCloud: true },
  withBase: (p: string) => p,
}));

async function offersCloud(cloud: CloudConfig | null) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response(JSON.stringify(cloud))),
  );
  const wrapper = mount(DestinationForm, {
    global: {
      plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
      stubs: { WebhookDestinationForm: true },
    },
  });
  await flushPromises();
  return wrapper.text().includes("notifications.destination-form.cloud-title");
}

afterEach(() => vi.unstubAllGlobals());

describe("<DestinationForm />", () => {
  test("lists Dozzle Cloud only when it is linked or this person can link it", async () => {
    expect(await offersCloud(null)).toBe(true);
    Object.assign(config, { canLinkCloud: false });
    expect(await offersCloud(null)).toBe(false);
    expect(await offersCloud({ prefix: "x", linked: true, streamLogs: true })).toBe(true);
  });
});
