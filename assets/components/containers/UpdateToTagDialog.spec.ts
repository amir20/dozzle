/**
 * @vitest-environment jsdom
 */
import { flushPromises, mount } from "@vue/test-utils";
import { createI18n } from "vue-i18n";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import UpdateToTagDialog from "./UpdateToTagDialog.vue";
import { containerFixture } from "@/testing/containerFixture";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [], imageCheckMode: "manual" },
  withBase: (path: string) => path,
}));

const i18n = createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false, messages: { en: {} } });

beforeAll(() => {
  // jsdom has no modal dialogs, nor scrolling.
  HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
    this.setAttribute("open", "");
  };
  HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
    this.removeAttribute("open");
  };
  HTMLElement.prototype.scrollIntoView ??= () => {};
});

afterEach(() => {
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
});

async function openDialog(response: Partial<Response>, image = "nginx:1.28-alpine") {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(response));
  const wrapper = mount(UpdateToTagDialog, { global: { plugins: [i18n] }, attachTo: document.body });
  await wrapper.vm.open(containerFixture({ image }));
  await flushPromises();
  const input = document.querySelector<HTMLInputElement>("[data-testid=update-tag]")!;
  return {
    wrapper,
    input,
    offered: () => [...document.querySelectorAll("[data-testid=tag-suggestion]")].map((li) => li.textContent?.trim()),
    type: async (value: string) => {
      input.value = value;
      input.dispatchEvent(new Event("input"));
      await flushPromises();
    },
    key: async (key: string) => {
      const event = new KeyboardEvent("keydown", { key, cancelable: true });
      input.dispatchEvent(event);
      await flushPromises();
      return event;
    },
  };
}

// As the API ranks them.
const tags = ["1.30-alpine", "1.29-alpine", "1.28-alpine", "latest", "1.28"];

describe("<UpdateToTagDialog />", () => {
  test("offers every tag until something is typed, then narrows", async () => {
    const { offered, type } = await openDialog({ ok: true, json: async () => ({ tags, complete: true }) });
    expect(offered()).toHaveLength(5);
    expect(offered()[0]).toBe("1.30-alpine");
    await type("1.2");
    expect(offered()).toEqual(["1.29-alpine", "1.28-alpine", "1.28"]);
  });

  test("Enter takes the highlighted tag instead of updating", async () => {
    const { input, key, wrapper } = await openDialog({ ok: true, json: async () => ({ tags, complete: true }) });
    await key("ArrowDown");
    await key("ArrowDown");
    expect((await key("Enter")).defaultPrevented).toBe(true);
    expect(input.value).toBe("1.29-alpine");
    expect(wrapper.emitted("confirm")).toBeUndefined();
    expect((await key("Enter")).defaultPrevented, "nothing highlighted, so the form submits").toBe(false);
  });

  test("warns only when the container is a Dozzle", async () => {
    const warning = () => document.querySelector("[data-testid=dozzle-warning]");
    await openDialog({ ok: false });
    expect(warning()).toBeNull();
    document.body.innerHTML = "";
    await openDialog({ ok: false }, "ghcr.io/amir20/dozzle:v11");
    expect(warning()).not.toBeNull();
  });

  test("any tag can be typed when the registry can't be asked", async () => {
    const { offered, type, wrapper } = await openDialog({ ok: false });
    expect(offered()).toEqual([]);
    await type("9.9");
    document.querySelector("form")!.dispatchEvent(new Event("submit", { cancelable: true }));
    expect(wrapper.emitted("confirm")?.[0][0]).toBe("9.9");
  });
});
