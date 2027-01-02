/** @vitest-environment jsdom */
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { effectScope, inject, ref } from "vue";
import { createI18n } from "vue-i18n";
import { createMemoryHistory, createRouter } from "vue-router";
import { ComplexLogEntry, SimpleLogEntry } from "@/models/LogEntry";
import type { RemovedContainer } from "@/types/generated/container";
import type { CloudLogHit } from "@/composable/cloud/cloudLogSearch";
import { hitToLogEvent, useRemovedContainerLogs } from "@/composable/cloud/removedContainerLogs";
import { asLogEntry } from "@/models/LogEntry";
import { loggingContextKey } from "@/composable/logs/logContext";
import config from "@/stores/config";
import RemovedContainerLog from "./RemovedContainerLog.vue";

vi.mock("@/stores/config", () => ({
  default: { base: "", hosts: [{ id: "host", name: "test host" }], enableCloud: true, canLinkCloud: true },
  withBase: (path: string) => path,
}));

const NS = 1e6;
const hit = (ms: number, message = `line ${ms}`): CloudLogHit => ({
  ts: ms * NS,
  hostId: "host",
  containerId: "gone123",
  containerName: "worker",
  message,
  stream: "stdout",
  level: "info",
  logId: ms,
});

const record: RemovedContainer = {
  id: "gone123",
  name: "worker",
  host: "host",
  image: "acme/worker:2",
  exitCode: 137,
  finishedAt: "2026-11-29T14:01:00Z",
  removedAt: "2026-11-29T14:02:05Z",
};

let filters: { streamConfig: { stdout: boolean; stderr: boolean }; levels: Set<string> };
let responses: Array<{ status: number; body?: unknown }>;
let requested: string[];

beforeEach(() => {
  setActivePinia(createPinia());
  requested = [];
  responses = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      requested.push(url);
      const next = responses.shift() ?? { status: 200, body: { hits: [] } };
      return new Response(next.body === undefined ? null : JSON.stringify(next.body), { status: next.status });
    }),
  );
  Element.prototype.scrollIntoView = vi.fn();
});

async function render(props: { removed?: RemovedContainer; cloud: boolean; date?: Date }) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: "/:p(.*)", component: { template: "<div />" } }],
  });
  await router.push("/container/gone123");
  const wrapper = mount(RemovedContainerLog, {
    props: { id: "gone123", ...props },
    global: {
      plugins: [router, createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
      stubs: {
        ScrollableView: { template: "<div><slot name='header' /><slot /></div>" },
        StoppedContainerStat: true,
        InlineNotice: { template: "<div data-testid='notice'><slot /></div>" },
        ContainerTitle: {
          props: ["container"],
          template: "<span data-testid='removed-name'>{{ container.name }}</span>",
        },
        Popover: { template: "<div><slot name='trigger' /><slot /></div>" },
        // Stands in for the chip: hands the test the context its rows would change.
        LogFilterMenu: {
          setup() {
            filters = inject(loggingContextKey)!;
            return {};
          },
          template: "<span data-testid='filters' />",
        },
        LogList: {
          props: ["messages"],
          template:
            "<ul><li v-for='m in messages' :key='m.id' :data-time='m.date.getTime()' :id='String(m.id)' /></ul>",
        },
      },
    },
  });
  await flushPromises();
  return wrapper;
}

describe("removed container view", () => {
  test("without Cloud it names the container and never asks Cloud", async () => {
    const wrapper = await render({ removed: record, cloud: false });
    expect(requested).toEqual([]);
    expect(wrapper.find("[data-testid=removed-local]").text()).toContain("removed-container.local-only");
    expect(wrapper.get("[data-testid=removed-connect]").attributes("href")).toBe("/settings/cloud");
    expect(wrapper.find("[data-testid=removed-banner]").exists()).toBe(false);
  });

  test("without Cloud, someone who can't link it is only told it was removed", async () => {
    Object.assign(config, { canLinkCloud: false });
    const wrapper = await render({ removed: record, cloud: false });
    Object.assign(config, { canLinkCloud: true });
    expect(wrapper.get("[data-testid=removed-local]").text()).toBe("removed-container.local-only");
  });

  test("Cloud with no lines is the muted empty state, and says nothing was found", async () => {
    const wrapper = await render({ removed: record, cloud: true });
    expect(requested[0]).toBe("/api/cloud/search/logs?containerId=gone123&limit=200");
    expect(wrapper.find("[data-testid=removed-empty]").text()).toContain("removed-container.no-logs");
    expect(wrapper.find("[data-testid=removed-empty] a").attributes("href")).toContain("min-level");
    expect(wrapper.emitted("loaded")).toEqual([[false]]);
  });

  test("a failed load offers a retry and does not claim Cloud has nothing", async () => {
    responses = [{ status: 504 }, { status: 504 }];
    const wrapper = await render({ cloud: true });
    expect(wrapper.text()).toContain("removed-container.load-failed");
    expect(wrapper.emitted("loaded")).toBeUndefined();
  });

  test("an older Cloud answering 204 reads as no lines, not an error", async () => {
    responses = [{ status: 204 }];
    const wrapper = await render({ removed: record, cloud: true });
    expect(wrapper.find("[data-testid=removed-empty]").exists()).toBe(true);
  });

  test("all of a container's lines end at the start marker, oldest first, with the end marker below", async () => {
    responses = [{ status: 200, body: { hits: [hit(3000), hit(2000)], hasMore: false, windowStart: 1000 * NS } }];
    const wrapper = await render({ removed: record, cloud: true });

    expect(wrapper.find("[data-testid=removed-banner]").attributes("title")).toBe("removed-container.banner");
    expect(wrapper.find("[data-testid=removed-top]").text()).toBe("removed-container.start-of-logs");
    expect(wrapper.findAll("li[data-time]").map((li) => li.attributes("data-time"))).toEqual(["2000", "3000"]);
    const end = wrapper.find("[data-testid=removed-end]").text();
    expect(end).toContain("removed-container.stopped");
    expect(end).toContain("removed-container.exit");
    expect(end).toContain("removed-container.removed-at");
    expect(wrapper.emitted("loaded")).toEqual([[true]]);
  });

  test("lines that reach back to the retention edge say older ones are past it", async () => {
    responses = [{ status: 200, body: { hits: [hit(3000), hit(1000)], hasMore: false, windowStart: 1000 * NS } }];
    const wrapper = await render({ removed: record, cloud: true });
    expect(wrapper.find("[data-testid=removed-top]").text()).toBe("removed-container.past-retention");
  });

  test("with no local record the header comes from Cloud's lines, and the end marker only says what it knows", async () => {
    responses = [{ status: 200, body: { hits: [hit(2000)], hasMore: false } }];
    const wrapper = await render({ cloud: true });
    expect(wrapper.find("[data-testid=removed-name]").text()).toBe("worker");
    expect(wrapper.find("[data-testid=removed-end]").text()).toBe("removed-container.stopped");
  });

  test("the filter chip narrows Cloud's lines by stream and level, as on a live page", async () => {
    responses = [
      {
        status: 200,
        body: {
          hits: [{ ...hit(3000), level: "error", stream: "stderr" }, hit(2000), { ...hit(1000), level: "debug" }],
          hasMore: false,
        },
      },
    ];
    const wrapper = await render({ removed: record, cloud: true });
    expect(wrapper.find("[data-testid=filters]").exists()).toBe(true);
    expect(wrapper.findAll("li[data-time]")).toHaveLength(3);

    filters.streamConfig.stderr = false;
    await flushPromises();
    expect(wrapper.findAll("li[data-time]").map((li) => li.attributes("data-time"))).toEqual(["1000", "2000"]);

    filters.levels.delete("debug");
    await flushPromises();
    expect(wrapper.findAll("li[data-time]").map((li) => li.attributes("data-time"))).toEqual(["2000"]);
  });

  test("a swarm task's removed name is titled as the live one, without its task id", async () => {
    const wrapper = await render({
      removed: { ...record, name: "shop_api.1.s94hadg1s1cgtvn9un26pg9rs" },
      cloud: false,
    });
    expect(wrapper.find("[data-testid=removed-name]").text()).toBe("shop_api.1");
  });

  test("a record read back from Cloud says when its last line was, even when it arrives after the view", async () => {
    responses = [{ status: 200, body: { hits: [hit(2000)], hasMore: false } }];
    const wrapper = await render({ cloud: true });
    await wrapper.setProps({ removed: { ...record, fromCloud: true } });
    expect(wrapper.find("[data-testid=removed-end]").text()).toContain("removed-container.last-log");
    expect(wrapper.text()).not.toContain("removed-container.removed-at");
  });

  test("a deep link pages back until its moment is loaded, then centres that line", async () => {
    responses = [
      { status: 200, body: { hits: [hit(9000), hit(8000)], hasMore: true, nextBefore: String(8000 * NS) } },
      { status: 200, body: { hits: [hit(5000), hit(4000)], hasMore: true, nextBefore: String(4000 * NS) } },
    ];
    const wrapper = await render({ removed: record, cloud: true, date: new Date(5000) });
    expect(requested[1]).toContain(`before=${8000 * NS}`);
    expect(requested).toHaveLength(2);
    const target = wrapper.find("li[data-time='5000']");
    expect(target.classes()).toContain("log-permalink-target");
    expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({ block: "center" });
  });
});

describe("useRemovedContainerLogs", () => {
  test("the cursor goes back exactly as Cloud sent it, nanoseconds and all", async () => {
    // 1764400000000999999 is past what a JS number holds: as a number it would come
    // back rounded up to ...001000000, inside the page already read.
    responses = [
      { status: 200, body: { hits: [hit(9000)], hasMore: true, nextBefore: "1764400000000999999" } },
      { status: 200, body: { hits: [hit(5000)], hasMore: false } },
    ];
    const scope = effectScope();
    const logs = scope.run(() => useRemovedContainerLogs(ref("gone123")))!;
    await logs.load();
    await logs.loadOlder();
    expect(requested[1]).toContain("before=1764400000000999999");
    scope.stop();
  });

  test("an older page that fails is an error to retry, never the start of the logs", async () => {
    responses = [
      {
        status: 200,
        body: { hits: [hit(9000), hit(8000)], hasMore: true, nextBefore: String(8000 * NS), windowStart: NS },
      },
      { status: 504 },
      { status: 504 },
      { status: 200, body: { hits: [hit(5000)], hasMore: false, windowStart: NS } },
    ];
    const scope = effectScope();
    const logs = scope.run(() => useRemovedContainerLogs(ref("gone123")))!;
    await logs.load();

    await logs.loadOlder();
    expect(logs.olderFailed.value).toBe(true);
    expect(logs.hasMore.value).toBe(true);
    expect(logs.startReached.value).toBe(false);

    await logs.loadOlder();
    expect(requested[3]).toContain(`before=${8000 * NS}`);
    expect(logs.olderFailed.value).toBe(false);
    expect(logs.startReached.value).toBe(true);
    scope.stop();
  });
});

describe("hitToLogEvent", () => {
  test("keeps numbers as they were logged", () => {
    const line = '{"id":1872934567890123457,"price":10.50}';
    expect(JSON.stringify(hitToLogEvent(hit(1, line), 1).m)).toBe(line);
  });

  test("a JSON line renders as a structured entry and a plain one as text", () => {
    expect(asLogEntry(hitToLogEvent(hit(1, '{"msg":"hi","level":"warn"}'), 1))).toBeInstanceOf(ComplexLogEntry);
    const plain = asLogEntry(hitToLogEvent({ ...hit(1, "plain"), level: "ERROR", stream: "stderr" }, 1));
    expect(plain).toBeInstanceOf(SimpleLogEntry);
    expect(plain.level).toBe("error");
    expect(plain.std).toBe("stderr");
  });

  test("escapes HTML like the live stream does, since the entries render with v-html", () => {
    const xss = "<img src=x onerror=alert(1)>";
    expect(hitToLogEvent(hit(1, xss), 1).m).toBe("&lt;img src=x onerror=alert(1)&gt;");
    expect(hitToLogEvent(hit(1, `a\n${xss}`), 1).m).toEqual([{ m: "a" }, { m: "&lt;img src=x onerror=alert(1)&gt;" }]);
    const json = hitToLogEvent(hit(1, JSON.stringify({ msg: xss, n: 3, nested: { list: [xss] } })), 1);
    expect(json.m).toEqual({
      msg: "&lt;img src=x onerror=alert(1)&gt;",
      n: 3,
      nested: { list: ["&lt;img src=x onerror=alert(1)&gt;"] },
    });
    expect(json.rm).toContain(xss);
  });
});

describe("removed container export", () => {
  test("copy and download read every stored page, oldest first, as time and line", async () => {
    responses = [
      { status: 200, body: { hits: [hit(9000), hit(8000)], hasMore: true, nextBefore: "7999999999" } },
      { status: 200, body: { hits: [hit(5000)], hasMore: false } },
    ];
    const scope = effectScope();
    const logs = scope.run(() => useRemovedContainerLogs(ref("gone123")))!;
    const text = await logs.exportText();
    expect(requested[1]).toContain("before=7999999999");
    expect(text.split("\n").map((l) => l.slice(0, 24))).toEqual([
      new Date(5000).toISOString(),
      new Date(8000).toISOString(),
      new Date(9000).toISOString(),
    ]);
    scope.stop();
  });
});
