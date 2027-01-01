/**
 * @vitest-environment jsdom
 */
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import SetupWizard from "./SetupWizard.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [], mode: "server", authProvider: "none", enableCloud: true, canLinkCloud: true },
  withBase: (path: string) => path,
}));

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
  window.location.hash = "";
});

describe("<SetupWizard />", () => {
  test("back from a link that failed, it is on the Cloud step again and says so", async () => {
    HTMLDialogElement.prototype.showModal ??= () => {};
    HTMLDialogElement.prototype.close ??= () => {};
    const status = { mode: "server", authProvider: "none", locked: {}, pending: {}, agents: [], canAddAgents: true };
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response(JSON.stringify(status))),
    );
    writeSetupResume("hosts");
    window.location.hash = "#cloudLinkFailed";

    const wrapper = mount(SetupWizard, {
      global: { plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })] },
    });
    await flushPromises();

    expect(wrapper.text()).toContain("setup.cloud.title");
    expect(wrapper.text()).toContain("setup.error.generic");
    // Dropped, so the page's own notice doesn't wait behind the dialog.
    expect(window.location.hash).toBe("");
    wrapper.unmount();
  });
});
