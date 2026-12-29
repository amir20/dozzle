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
