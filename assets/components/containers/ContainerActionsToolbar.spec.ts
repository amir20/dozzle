/**
 * @vitest-environment jsdom
 */
import { mount } from "@vue/test-utils";
import { createI18n } from "vue-i18n";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeAll, beforeEach, describe, expect, test, vi } from "vitest";
import { nextTick } from "vue";
import ContainerActionsToolbar from "./ContainerActionsToolbar.vue";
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
  useRouter: () => ({
    push: vi.fn(),
    replace: vi.fn(),
    resolve: (to: unknown) => ({ href: typeof to === "string" ? to : "/show" }),
  }),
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

function mountToolbar(state: ContainerState = "running") {
  return mount(ContainerActionsToolbar, {
    attachTo: document.body,
    props: { container: containerFixture({ id: "abc", name: "web", state }) },
    global: { plugins: [i18n] },
  });
}

// A menu row by its label, which the spec's i18n leaves as the key.
const row = (wrapper: ReturnType<typeof mountToolbar>, action: string) =>
  wrapper.findAll("button").find((b) => b.text() === `toolbar.${action}`)!;
const dialog = () => document.body.querySelector("dialog")!;
const actionUrl = (action: string) => `/api/hosts/localhost/containers/abc/actions/${action}`;

describe("ContainerActionsToolbar actions", () => {
  test("the menu button has a name", () => {
    expect(mountToolbar().get("[data-testid=log-actions]").attributes("aria-label")).toBe("label.more-options");
  });

  test.each(["stop", "restart"])("%s asks first, and runs once confirmed", async (action) => {
    const wrapper = mountToolbar();
    await row(wrapper, action).trigger("click");
    await nextTick();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(dialog().hasAttribute("open")).toBe(true);
    expect(dialog().querySelector("ul")?.textContent?.trim()).toBe("web");

    dialog().querySelector<HTMLButtonElement>("button.text-error")!.click();
    expect(fetchMock).toHaveBeenCalledWith(actionUrl(action), expect.anything());
  });

  test.each(["stop", "restart"])("shift+click on %s skips the dialog", async (action) => {
    const wrapper = mountToolbar();
    await row(wrapper, action).trigger("click", { shiftKey: true });
    await nextTick();
    expect(fetchMock).toHaveBeenCalledWith(actionUrl(action), expect.anything());
    expect(dialog().hasAttribute("open")).toBe(false);
  });

  test("cancel leaves the container alone", async () => {
    const wrapper = mountToolbar();
    await row(wrapper, "stop").trigger("click");
    await nextTick();
    [...dialog().querySelectorAll<HTMLButtonElement>(".modal-box button")]
      .find((b) => b.textContent?.trim() === "button.cancel")!
      .click();
    await nextTick();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(dialog().hasAttribute("open")).toBe(false);
  });

  test("holding shift says the menu will act right away", async () => {
    const wrapper = mountToolbar();
    expect(row(wrapper, "stop")).toBeDefined();
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Shift", shiftKey: true }));
    await nextTick();
    expect(row(wrapper, "stop-now")).toBeDefined();
    expect(row(wrapper, "restart-now")).toBeDefined();
    document.dispatchEvent(new KeyboardEvent("keyup", { key: "Shift", shiftKey: false }));
    await nextTick();
    expect(row(wrapper, "stop")).toBeDefined();
  });

  test("start runs right away", async () => {
    const wrapper = mountToolbar("exited");
    await row(wrapper, "start").trigger("click");
    expect(fetchMock).toHaveBeenCalledWith(actionUrl("start"), expect.anything());
    expect(dialog().hasAttribute("open")).toBe(false);
  });
});

test("the permalink is the app's address, unless the app has other copies", async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("isSecureContext", true);
  Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
  const labels = { "com.docker.compose.project": "shop", "com.docker.compose.service": "web" };
  const store = useContainerStore();
  const copied = async () => {
    writeText.mockClear();
    const wrapper = mountToolbar();
    await wrapper
      .findAll("button")
      .find((a) => a.text() === "toolbar.copy-permalink")!
      .trigger("click");
    await vi.waitFor(() => expect(writeText).toHaveBeenCalled());
    wrapper.unmount();
    return new URL(writeText.mock.calls[0][0]).pathname;
  };
  store.containers = [containerFixture({ id: "abc", name: "web", labels })];
  expect(await copied()).toBe("/app/localhost/shop/web");
  store.containers = [...store.containers, containerFixture({ id: "def", name: "web-2", labels })];
  expect(await copied()).toBe("/show");
});
