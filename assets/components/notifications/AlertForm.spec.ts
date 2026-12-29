// @vitest-environment jsdom
import { createTestingPinia } from "@pinia/testing";
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import { useCloudConfig } from "@/composable/cloud/cloudConfig";
import { takeLinkAlert } from "@/composable/cloud/askAfterLink";
import config from "@/stores/config";
import EventSource from "@/testing/eventSourceMock";
import type { NotificationRule } from "@/types/notifications";
import AlertForm from "./AlertForm.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [], enableCloud: true, canLinkCloud: true },
  withBase: (path: string) => path,
}));

const prefill = { name: "db: boom", containerExpression: 'name contains "db"', logExpression: 'level == "error"' };
let requests: string[];
let destinations: object[];

async function render(props: object = { prefill }) {
  const wrapper = mount(AlertForm, {
    props,
    global: {
      plugins: [
        createTestingPinia({ createSpy: vi.fn }),
        createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false }),
      ],
      stubs: { ExpressionField: true, LogList: true },
    },
  });
  await flushPromises();
  return wrapper;
}
const cloud = (w: Awaited<ReturnType<typeof render>>) => w.find("[data-testid=first-destination-cloud]");

describe("<AlertForm /> with nowhere to send it yet", () => {
  beforeEach(() => {
    global.EventSource = EventSource;
    sessionStorage.clear();
    requests = [];
    destinations = [];
    useCloudConfig().cloudConfig.value = null;
    Object.assign(config, { canLinkCloud: true });
    vi.stubGlobal("fetch", (url: string) => {
      requests.push(url);
      // The link never finishes, so the page stays put.
      if (url === "/api/cloud/link") return new Promise(() => {});
      return Promise.resolve(new Response(JSON.stringify(url.endsWith("dispatchers") ? destinations : {})));
    });
  });
  afterEach(() => vi.unstubAllGlobals());

  test("offers Cloud and a webhook, and Cloud keeps the draft", async () => {
    const w = await render();
    expect(w.find("[data-testid=first-destination-webhook]").exists()).toBe(true);
    await cloud(w).trigger("click");
    expect(requests).toContain("/api/cloud/link");
    expect(takeLinkAlert()).toMatchObject(prefill);
  });

  test("not once there is a destination, not without the right to link, not when editing", async () => {
    destinations = [{ id: 1, name: "hook", type: "webhook" }];
    expect(cloud(await render()).exists()).toBe(false);
    destinations = [];
    const alert = { id: 1, ...prefill, enabled: true } as unknown as NotificationRule;
    expect(cloud(await render({ alert })).exists()).toBe(false);
    Object.assign(config, { canLinkCloud: false });
    expect(cloud(await render()).exists()).toBe(false);
  });
});

describe("<AlertForm /> switching alert type on edit", () => {
  const dispatcher = { id: 1, name: "hook", type: "webhook" };
  let savedBody: Record<string, unknown> | undefined;

  beforeEach(() => {
    global.EventSource = EventSource;
    sessionStorage.clear();
    savedBody = undefined;
    useCloudConfig().cloudConfig.value = null;
    vi.stubGlobal("fetch", (url: string, init?: RequestInit) => {
      if (url.endsWith("dispatchers")) return Promise.resolve(new Response(JSON.stringify([dispatcher])));
      if (init?.method === "PUT" && typeof init.body === "string") {
        savedBody = JSON.parse(init.body) as Record<string, unknown>;
      }
      return Promise.resolve(new Response(JSON.stringify({})));
    });
  });
  afterEach(() => vi.unstubAllGlobals());

  async function switchAndSave(alert: NotificationRule, targetIndex: number, expression: string) {
    const w = mount(AlertForm, {
      props: { alert },
      global: {
        plugins: [
          createTestingPinia({ createSpy: vi.fn }),
          createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false }),
        ],
        stubs: {
          ExpressionField: {
            props: ["modelValue"],
            emits: ["update:modelValue"],
            template:
              '<input data-testid="expr" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />',
          },
          LogList: true,
        },
      },
    });
    await flushPromises();

    // Step 1 alert type buttons: 0 = log, 1 = metric, 2 = event.
    await w.findAll("section")[0].findAll("button")[targetIndex].trigger("click");
    await flushPromises();

    // Condition ExpressionField is the second one (after container filter).
    await w.findAll("[data-testid=expr]")[1].setValue(expression);
    await flushPromises();

    await w.find("button.btn-primary").trigger("click");
    await flushPromises();
    w.unmount();
  }

  test("clears eventExpression and sampleWindow when switching an event alert to log", async () => {
    const alert = {
      id: 1,
      name: "crash",
      enabled: true,
      dispatcher,
      containerExpression: 'name contains "api"',
      eventExpression: 'name == "die"',
      cooldown: 10,
    } as unknown as NotificationRule;

    await switchAndSave(alert, 0, 'level == "error"');

    expect(savedBody).toMatchObject({
      logExpression: 'level == "error"',
      metricExpression: "",
      eventExpression: "",
      sampleWindow: 0,
    });
  });

  test("clears eventExpression when switching an event alert to metric", async () => {
    const alert = {
      id: 1,
      name: "crash",
      enabled: true,
      dispatcher,
      containerExpression: 'name contains "api"',
      eventExpression: 'name == "die"',
      sampleWindow: 0,
      cooldown: 10,
    } as unknown as NotificationRule;

    await switchAndSave(alert, 1, "cpu > 80");

    expect(savedBody).toMatchObject({
      metricExpression: "cpu > 80",
      logExpression: "",
      eventExpression: "",
      sampleWindow: 15,
    });
  });

  test("clears metricExpression, eventExpression, and sampleWindow when switching a metric alert to log", async () => {
    const alert = {
      id: 1,
      name: "high cpu",
      enabled: true,
      dispatcher,
      containerExpression: 'name contains "api"',
      metricExpression: "cpu > 80",
      sampleWindow: 60,
      cooldown: 300,
    } as unknown as NotificationRule;

    await switchAndSave(alert, 0, 'level == "error"');

    expect(savedBody).toMatchObject({
      logExpression: 'level == "error"',
      metricExpression: "",
      eventExpression: "",
      sampleWindow: 0,
    });
  });
});
