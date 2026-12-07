/**
 * @vitest-environment jsdom
 */
import { mount } from "@vue/test-utils";
import { createI18n } from "vue-i18n";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeAll, beforeEach, describe, expect, test, vi } from "vitest";
import { nextTick } from "vue";
import ContainerPopup from "./ContainerPopup.vue";
import type { ContainerState } from "@/types/Container";
import { containerFixture } from "@/testing/containerFixture";
import { EventSourceMock } from "@/testing/eventSourceMock";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [], enableActions: true, mode: "server" },
  withBase: (path: string) => path,
}));
vi.mock("vue-router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("vue-router")>()),
  useRoute: () => ({ name: "/", params: {}, query: {} }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), resolve: () => ({ href: "/" }) }),
}));

const i18n = createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false, messages: { en: {} } });

beforeAll(() => {
  // jsdom has no modal dialogs.
  HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
    this.setAttribute("open", "");
  };
  HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
    this.removeAttribute("open");
    this.dispatchEvent(new Event("close"));
  };
});

let fetchMock: ReturnType<typeof vi.fn>;
beforeEach(() => {
  setActivePinia(createPinia());
  // The pinned store reads the container store, which opens the events stream.
  vi.stubGlobal("EventSource", EventSourceMock);
  fetchMock = vi.fn().mockResolvedValue({ ok: true });
  vi.stubGlobal("fetch", fetchMock);
});
afterEach(() => {
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

function mountPopup(state: ContainerState = "running") {
  return mount(ContainerPopup, {
    attachTo: document.body,
    props: { container: containerFixture({ id: "abc", name: "web", state }) },
    global: {
      plugins: [i18n],
      stubs: {
        ContainerIcon: true,
        ContainerHealth: true,
        ContainerStatCell: true,
        ContainerUptime: true,
        RelativeTime: true,
        ContainerLink: true,
      },
    },
  });
}

const dialog = () => document.body.querySelector("dialog")!;
const actionUrl = (action: string) => `/api/hosts/localhost/containers/abc/actions/${action}`;

describe("ContainerPopup actions", () => {
  test.each(["stop", "restart"])("%s asks first, and runs once confirmed", async (action) => {
    const wrapper = mountPopup();
    await wrapper.find(`button[aria-label="toolbar.${action}"]`).trigger("click");
    await nextTick();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(dialog().hasAttribute("open")).toBe(true);
    expect(dialog().querySelector("ul")?.textContent?.trim()).toBe("web");

    dialog().querySelector<HTMLButtonElement>("button.text-error")!.click();
    expect(fetchMock).toHaveBeenCalledWith(actionUrl(action), expect.anything());
  });

  test.each(["stop", "restart"])("shift+click on %s skips the dialog", async (action) => {
    const wrapper = mountPopup();
    await wrapper.find(`button[aria-label="toolbar.${action}"]`).trigger("click", { shiftKey: true });
    await nextTick();
    expect(fetchMock).toHaveBeenCalledWith(actionUrl(action), expect.anything());
    expect(dialog().hasAttribute("open")).toBe(false);
  });

  test("cancel leaves the container alone", async () => {
    const wrapper = mountPopup();
    await wrapper.find('button[aria-label="toolbar.stop"]').trigger("click");
    await nextTick();
    [...dialog().querySelectorAll<HTMLButtonElement>(".modal-box button")]
      .find((b) => b.textContent?.trim() === "button.cancel")!
      .click();
    await nextTick();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(dialog().hasAttribute("open")).toBe(false);
  });

  test("start runs right away", async () => {
    const wrapper = mountPopup("exited");
    await wrapper.find('button[aria-label="toolbar.start"]').trigger("click");
    expect(fetchMock).toHaveBeenCalledWith(actionUrl("start"), expect.anything());
    expect(dialog().hasAttribute("open")).toBe(false);
  });
});
