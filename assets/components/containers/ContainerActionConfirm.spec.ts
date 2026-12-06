/**
 * @vitest-environment jsdom
 */
import { mount } from "@vue/test-utils";
import { createI18n } from "vue-i18n";
import { afterEach, beforeAll, describe, expect, test, vi } from "vitest";
import { nextTick } from "vue";
import ContainerActionConfirm from "./ContainerActionConfirm.vue";
import { containerFixture } from "@/testing/containerFixture";
import type { BulkPlan } from "@/composable/containers/bulkContainerActions";

const media = vi.hoisted(() => ({ canHover: { value: true } }));
vi.mock("@/composable/ui/media", async () => {
  const { ref } = await import("vue");
  const canHover = ref(true);
  media.canHover = canHover;
  return { canHover, isMobile: ref(false) };
});

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [] },
  withBase: (path: string) => path,
}));

const i18n = createI18n({
  legacy: false,
  locale: "en",
  missingWarn: false,
  fallbackWarn: false,
  messages: {
    en: {
      button: { cancel: "Cancel" },
      toolbar: {
        stop: "Stop",
        restart: "Restart",
        "bulk-confirm-stop": "Stop 1 container? | Stop {count} containers?",
        "shift-click-skips": "Shift+click skips this",
      },
    },
  },
});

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

afterEach(() => {
  document.body.innerHTML = "";
  media.canHover.value = true;
});

const plan = (): BulkPlan => ({
  action: "stop",
  targets: [containerFixture({ id: "a", name: "web" })],
  skippedSelf: false,
});

async function open(skipHint: boolean) {
  const wrapper = mount(ContainerActionConfirm, {
    attachTo: document.body,
    props: { plan: undefined, skipHint, "onUpdate:plan": (value?: BulkPlan) => wrapper.setProps({ plan: value }) },
    global: { plugins: [i18n] },
  });
  await wrapper.setProps({ plan: plan() });
  await nextTick();
  return wrapper;
}

const dialog = () => document.body.querySelector("dialog")!;
const button = (text: string) =>
  [...dialog().querySelectorAll<HTMLButtonElement>(".modal-box button")].find((b) => b.textContent?.trim() === text)!;

describe("ContainerActionConfirm", () => {
  test("names the container and opens", async () => {
    await open(true);
    expect(dialog().hasAttribute("open")).toBe(true);
    expect(dialog().querySelector("h2")?.textContent?.trim()).toBe("Stop 1 container?");
    expect(dialog().querySelector("ul")?.textContent?.trim()).toBe("web");
    // A screen reader announces the dialog by its title.
    expect(document.getElementById(dialog().getAttribute("aria-labelledby")!)).toBe(dialog().querySelector("h2"));
  });

  test("confirm emits the plan and closes", async () => {
    const wrapper = await open(true);
    button("Stop").click();
    await nextTick();
    expect(wrapper.emitted("confirm")).toHaveLength(1);
    expect((wrapper.emitted("confirm")![0][0] as BulkPlan).targets[0].name).toBe("web");
    expect(dialog().hasAttribute("open")).toBe(false);
    expect(wrapper.props("plan")).toBeUndefined();
  });

  test("cancel closes without confirming", async () => {
    const wrapper = await open(true);
    button("Cancel").click();
    await nextTick();
    expect(wrapper.emitted("confirm")).toBeUndefined();
    expect(dialog().hasAttribute("open")).toBe(false);
  });

  test("tells a pointer user that shift+click skips it", async () => {
    await open(true);
    expect(dialog().textContent).toContain("Shift+click skips this");
  });

  test("leaves the hint out on a touch screen", async () => {
    media.canHover.value = false;
    await open(true);
    expect(dialog().textContent).not.toContain("Shift+click skips this");
  });

  test("leaves the hint out where shift+click does nothing", async () => {
    await open(false);
    expect(dialog().textContent).not.toContain("Shift+click skips this");
  });
});
