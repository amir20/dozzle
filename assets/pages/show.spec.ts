/** @vitest-environment jsdom */
import { flushPromises, mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { createMemoryHistory, createRouter } from "vue-router";
import EventSourceMock from "@/testing/eventSourceMock";
import { containerFixture } from "@/testing/containerFixture";
import type { ContainerInit } from "@/models/Container";
import type { RemovedContainer } from "@/types/generated/container";
import ShowPage from "./show.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: {
    base: "",
    hosts: [
      { id: "h1", name: "one" },
      { id: "h2", name: "two" },
    ],
  },
  withBase: (path: string) => path,
}));

const compose = (project: string, service: string) => ({
  "com.docker.compose.project": project,
  "com.docker.compose.service": service,
});
const taskId = (c: string) => c.repeat(25);
const task = (slot: string, id: string, service = "shop_api") => ({
  "com.docker.stack.namespace": "shop",
  "com.docker.swarm.service.name": service,
  "com.docker.swarm.service.id": "s1",
  "com.docker.swarm.task.id": id,
  "com.docker.swarm.task.name": `${service}.${slot}.${id}`,
  "com.docker.swarm.node.id": taskId("n"),
});

const running: Partial<ContainerInit>[] = [
  { id: "redis", name: "redis", host: "h1" },
  { id: "db1", name: "db", host: "h1", startedAt: new Date(1000) },
  { id: "db2", name: "db", host: "h2", startedAt: new Date(2000) },
  { id: "w1", name: "shop-web-1", host: "h1", labels: compose("shop", "web") },
  { id: "w2", name: "shop-web-2", host: "h1", labels: compose("shop", "web") },
  { id: "j1", name: "a-job-1", host: "h1", labels: compose("a", "job") },
  { id: "j2", name: "b-job-1", host: "h1", labels: compose("b", "job") },
  { id: "t1", name: `shop_api.1.${taskId("a")}`, host: "h2", labels: task("1", taskId("a")) },
];
const removed = (id: string, name: string, host = "h1", removedAt = "2026-12-01T00:00:00Z") =>
  ({ id, name, host, image: "image", finishedAt: removedAt, removedAt }) as RemovedContainer;

beforeEach(() => {
  setActivePinia(createPinia());
  vi.stubGlobal("EventSource", EventSourceMock);
  vi.spyOn(console, "warn").mockImplementation(() => {});
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.useFakeTimers();
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

async function show(query: string, gone: RemovedContainer[] = [], apps: Record<string, string> = {}) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      const app = apps[url.split("/").at(-2)!];
      return new Response(JSON.stringify({ app }), { status: app ? 200 : 404 });
    }),
  );
  const store = useContainerStore();
  store.containers = running.map((c) => containerFixture(c));
  store.removedContainers = gone;
  store.ready = true;
  const page = { template: "<i />" };
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: "/", name: "/", component: page },
      { path: "/show", name: "/show", component: ShowPage },
      { path: "/app/:path(.*)", component: page },
      { path: "/container/:id", name: "/container/[id]", component: page },
      { path: "/merged/:ids", name: "/merged/[ids]", component: page },
    ],
  });
  await router.push(`/show?${query}`);
  const wrapper = mount({ template: "<router-view />" }, { global: { plugins: [router] } });
  await vi.advanceTimersByTimeAsync(600);
  await flushPromises();
  const { fullPath } = router.currentRoute.value;
  wrapper.unmount();
  return fullPath;
}

test.each([
  ["a container's name", "name=redis", "/app/one/redis"],
  ["a moment is kept", "name=redis&at=2026-12-01T00:00:00Z&logId=7", "/app/one/redis?at=2026-12-01T00:00:00Z&logId=7"],
  ["the newest started wins", "name=db", "/app/two/db"],
  ["host", "name=db&host=h1", "/app/one/db"],
  ["hostname", "name=db&hostname=one", "/app/one/db"],
  ["another hostname", "name=redis&hostname=two", "/"],
  ["copies of one app", "name=shop-web-1,shop-web-2", "/app/one/shop/web"],
  ["different apps", "name=shop-web-2,redis", "/merged/w2,redis"],
  ["an unknown name is skipped", "name=redis,nothing", "/app/one/redis"],
  ["nothing", "name=nothing", "/"],
  ["no name", "", "/"],
])("%s", async (_, query, to) => {
  expect(decodeURIComponent(await show(query))).toBe(to);
});

test.each([
  ["the name an update parked it under", "name=redis-dozzle-old-0123456789ab", "/app/one/redis"],
  ["the same on two hosts is not certain", "name=db-dozzle-old-0123456789ab", "/"],
  ["a replaced task", `name=shop_api.1.${taskId("z")}`, "/app/swarm/shop/api"],
  ["a task that moved to another node", "name=shop_api.1&host=h1", "/app/swarm/shop/api"],
  ["a task of another service", `name=shop_apiv2.1.${taskId("z")}`, "/"],
  ["a compose service", "name=web", "/app/one/shop/web"],
  ["a service two projects have", "name=job", "/"],
  ["a service on another host", "name=web&host=h2", "/"],
])("gone or not a container: %s", async (_, query, to) => {
  expect(await show(query)).toBe(to);
});

test("a removed container opens the app the server knows it by", async () => {
  const gone = [removed("old", "shop-web-3"), removed("older", "shop-web-3", "h1", "2026-11-30T00:00:00Z")];
  expect(await show("name=shop-web-3", gone, { old: "h1/shop/web" })).toBe("/app/one/shop/web");
});

test("a removed container's name never opens another app that shares it", async () => {
  expect(await show("name=web", [removed("old", "web")])).toBe("/");
  const both = [removed("x", "api-9"), removed("y", "api-9", "h2")];
  expect(await show("name=api-9", both, { x: "h1/redis", y: "h1/redis" })).toBe("/");
});
