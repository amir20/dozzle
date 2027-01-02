/**
 * @vitest-environment jsdom
 */
import { flushPromises, mount } from "@vue/test-utils";
import { createI18n } from "vue-i18n";
import { afterEach, beforeAll, beforeEach, describe, expect, test, vi } from "vitest";
import AppAlertDialog from "./AppAlertDialog.vue";
import { alertTargetFor, APP_ALERTS } from "@/composable/notifications/alertForm";
import { containerFixture } from "@/testing/containerFixture";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [] },
  withBase: (path: string) => path,
}));

const i18n = createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false, messages: { en: {} } });
const container = containerFixture({ name: "web" });
const { expression: containerExpression } = alertTargetFor(container);
const [crash, unhealthy, error] = APP_ALERTS;
const hook = { id: 1, name: "hook", type: "webhook" };
const phone = { id: 2, name: "phone", type: "webhook" };
const rule = (id: number, alert: (typeof APP_ALERTS)[number], init = {}) => ({
  id,
  containerExpression,
  // Left out of an answer when empty.
  eventExpression: alert.eventExpression || undefined,
  logExpression: alert.logExpression,
  enabled: true,
  dispatcher: phone,
  ...init,
});

let rules: object[];
let dispatchers: object[];
let calls: { method: string; url: string; body?: Record<string, unknown> }[];

beforeAll(() => {
  HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
    this.setAttribute("open", "");
  };
  HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
    this.removeAttribute("open");
  };
});
beforeEach(() => {
  rules = [];
  dispatchers = [hook, phone];
  calls = [];
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    if (init.method !== "GET") {
      calls.push({ method: init.method!, url, body: init.body ? JSON.parse(init.body as string) : undefined });
    }
    return new Response(JSON.stringify(url.endsWith("dispatchers") ? dispatchers : rules));
  });
});
afterEach(() => {
  document.body.innerHTML = "";
  vi.unstubAllGlobals();
});

async function openPanel(of = container) {
  const wrapper = mount(AppAlertDialog, { global: { plugins: [i18n] }, attachTo: document.body });
  await wrapper.vm.open(of);
  await flushPromises();
  const box = (id: string) => document.querySelector<HTMLInputElement>(`[data-testid=app-alert-${id}]`);
  return {
    box,
    ticked: () => APP_ALERTS.map((a) => a.id).filter((id) => box(id)?.checked),
    saveButton: () => document.querySelector<HTMLButtonElement>("button.btn-primary")!,
    save: async () => {
      document.querySelector("form")!.dispatchEvent(new Event("submit", { cancelable: true }));
      await flushPromises();
    },
  };
}

describe("<AppAlertDialog />", () => {
  test("makes one rule for each ticked box", async () => {
    const { ticked, save } = await openPanel();
    expect(ticked()).toEqual(["crash", "unhealthy"]);
    await save();
    expect(calls.map((c) => c.method)).toEqual(["POST", "POST"]);
    expect(calls[0].body).toMatchObject({
      containerExpression,
      eventExpression: crash.eventExpression,
      dispatcherId: 1,
      enabled: true,
    });
  });

  test("shows the rules it made, and changes only what was changed", async () => {
    const edited = rule(4, unhealthy, { eventExpression: 'name == "stop"' });
    const elsewhere = rule(5, unhealthy, { containerExpression: "true" });
    rules = [rule(3, crash), edited, elsewhere];
    const { ticked, box, save } = await openPanel();
    expect(ticked()).toEqual(["crash"]);
    await save();
    expect(calls).toEqual([]);

    box("crash")!.click();
    await flushPromises();
    box("error")!.click();
    await save();
    expect(calls.map((c) => `${c.method} ${c.url}`)).toEqual([
      "DELETE /api/notifications/rules/3",
      "POST /api/notifications/rules",
    ]);
    expect(calls[1].body).toMatchObject({ logExpression: error.logExpression, cooldown: 3600, dispatcherId: 2 });
  });

  test("a paused rule shows as off, stays when left off and resumes when ticked", async () => {
    rules = [rule(3, crash), rule(4, unhealthy, { enabled: false })];
    const { ticked, box, save } = await openPanel();
    expect(ticked()).toEqual(["crash"]);
    await save();
    expect(calls).toEqual([]);
    box("unhealthy")!.click();
    await save();
    expect(calls).toEqual([
      { method: "PATCH", url: "/api/notifications/rules/4", body: { enabled: true, dispatcherId: 2 } },
    ]);
  });

  test("a paused rule beside one that is on stays paused", async () => {
    rules = [rule(3, crash), rule(4, crash, { enabled: false, dispatcher: hook })];
    const { ticked, save } = await openPanel();
    expect(ticked()).toEqual(["crash"]);
    await save();
    expect(calls).toEqual([]);
  });

  test("has nothing to save without a destination", async () => {
    dispatchers = [];
    const { saveButton, box } = await openPanel();
    expect(saveButton().disabled).toBe(true);
    expect(box("add-destination")).not.toBeNull();
  });

  test("leaves out health on Kubernetes, which does not report it", async () => {
    const pod = containerFixture({ id: "shop:web-1:web", labels: { "@k8s.workload.kind": "Deployment" } });
    const { box, ticked } = await openPanel(pod);
    expect(box("unhealthy")).toBeNull();
    expect(box("error")).not.toBeNull();
    expect(ticked()).toEqual(["crash"]);
  });
});
