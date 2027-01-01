/**
 * @vitest-environment jsdom
 */
import { createPinia, setActivePinia } from "pinia";
import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import { createMemoryHistory, createRouter } from "vue-router";
import type { Component } from "vue";
import type { App } from "@/models/appKey";
import type { Container, ContainerInit } from "@/models/Container";
import { containerFixture } from "@/testing/containerFixture";
import { EventSourceMock } from "@/testing/eventSourceMock";
import { useContainerStore } from "@/stores/container";
import HostPage from "@/pages/host/[id].vue";
import MergedPage from "@/pages/merged/[ids].vue";
import OwnerPage from "@/pages/owner/[name].vue";
import ServicePage from "@/pages/service/[name].vue";
import StackPage from "@/pages/stack/[name].vue";

vi.mock("@/stores/config", () => ({
  default: {
    base: "",
    hosts: [
      { id: "h1", name: "one" },
      { id: "h2", name: "two" },
    ],
  },
  withBase: (path: string) => path,
}));

const shown: { app?: App } = {};
const LogPage = {
  props: ["app"],
  setup: (props: { app?: App }) => () => {
    shown.app = props.app;
    return null;
  },
};
const blank = { template: "<i />" };
const pages: [string, string, Component][] = [
  ["/host/:id", "/host/[id]", HostPage],
  ["/merged/:ids", "/merged/[ids]", MergedPage],
  ["/owner/:name", "/owner/[name]", OwnerPage],
  ["/service/:name", "/service/[name]", ServicePage],
  ["/stack/:name", "/stack/[name]", StackPage],
  ["/app/:path(.*)", "/app/[...path]", blank],
];

async function open(path: string, containers: Container[], ready = true) {
  shown.app = undefined;
  const store = useContainerStore();
  store.containers = containers;
  store.ready = ready;
  const router = createRouter({
    history: createMemoryHistory(),
    routes: pages.map(([path, name, component]) => ({ path, name, component })),
  });
  await router.push(path);
  const i18n = createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false });
  mount({ template: "<router-view />" }, { global: { plugins: [router, i18n], stubs: { LogPage } } });
  await flushPromises();
  return { at: () => router.currentRoute.value.fullPath, store };
}

const container = (id: string, init: Partial<ContainerInit> = {}) =>
  containerFixture({ id, name: id, host: "h1", finishedAt: new Date(0), ...init });
const stopped = (id: string, minute: number, init: Partial<ContainerInit> = {}) =>
  container(id, { state: "exited", finishedAt: new Date(minute * 60_000), ...init });
const service = (name: string, stack?: string) => ({
  "com.docker.swarm.service.name": stack ? `${stack}_${name}` : name,
  ...(stack && { "com.docker.stack.namespace": stack }),
});
const all = () => shown.app?.all.map((c) => c.id);

beforeEach(() => {
  vi.stubGlobal("EventSource", EventSourceMock);
  setActivePinia(createPinia());
});

describe("a group's log", () => {
  test("goes back into the containers its apps replaced, and no others", async () => {
    await open("/stack/shop", [
      container("web2", { labels: service("web", "shop") }),
      container("db", { labels: service("db", "shop") }),
      stopped("web1", 1, { labels: service("web", "shop") }),
      stopped("elsewhere", 1, { labels: service("web", "blog") }),
    ]);
    expect(shown.app).toMatchObject({ key: "/stack/shop", name: "shop" });
    expect(shown.app?.copies.map((c) => c.id)).toEqual(["web2", "db"]);
    expect(all()).toEqual(["web2", "db", "web1"]);
    expect(shown.app?.group?.apps.map((a) => a.all.length)).toEqual([2, 1]);
  });

  test("of a host leaves out what ran on another", async () => {
    await open("/host/h1", [
      container("web.1", { labels: service("web") }),
      stopped("here", 2, { labels: service("web") }),
      stopped("there", 1, { host: "h2", labels: service("web") }),
    ]);
    expect(all()).toEqual(["web.1", "here"]);
  });

  test("picked by hand takes the past of those picked, and keeps one that is gone", async () => {
    const compose = { "com.docker.compose.project": "shop", "com.docker.compose.service": "web" };
    const { store } = await open("/merged/a,b", [
      container("a", { name: "shop-web-1", labels: compose }),
      container("b"),
      container("c", { name: "shop-web-2", labels: compose }),
      stopped("old1", 1, { name: "shop-web-1", labels: compose }),
      stopped("old2", 1, { name: "shop-web-2", labels: compose }),
    ]);
    expect(all()).toEqual(["a", "b", "old1"]);
    expect(shown.app?.key).toBe("/merged");

    store.containers = store.containers.filter((c) => c.id !== "b");
    await flushPromises();
    expect(shown.app?.copies.map((c) => [c.id, c.state])).toEqual([
      ["a", "running"],
      ["b", "deleted"],
    ]);

    // Compose puts d in the place of a: what a ran before still belongs to the page.
    store.containers = [
      ...store.containers.filter((c) => c.id !== "a"),
      container("d", { name: "shop-web-1", labels: compose }),
    ];
    await flushPromises();
    const ids = shown.app?.group?.apps.map((app) => app.all.map((c) => c.id));
    expect(ids).toEqual([["a", "old1"], ["b"]]);
  });

  test("is read from so many containers, the ones replaced last first", async () => {
    const labels = service("web", "shop");
    await open("/stack/shop", [
      container("web", { labels }),
      ...Array.from({ length: 150 }, (_, i) => stopped(`old${i}`, i + 1, { labels })),
    ]);
    expect(all()).toHaveLength(100);
    expect(all()!.slice(0, 2)).toEqual(["web", "old149"]);
  });
});

describe("an address from before apps", () => {
  test("goes on to the app with its query, once the list has arrived", async () => {
    const task = container("t1", { labels: service("web", "shop") });
    const { at, store } = await open("/service/shop_web?at=2026-12-30T01:00:00Z", [], false);
    expect(at()).toContain("/service/");
    store.containers = [task, container("x")];
    store.ready = true;
    await flushPromises();
    expect(at()).toBe("/app/swarm/shop/web?at=2026-12-30T01:00:00Z");
  });

  test("goes on to a service with nothing running", async () => {
    const { at } = await open("/service/web", [stopped("t1", 1, { labels: service("web") })]);
    expect(at()).toBe("/app/swarm/web");
  });

  test("stays when two apps answer to it, or none", async () => {
    const two = [container("t1", { labels: service("web", "shop") })];
    two.push(container("t2", { labels: { "com.docker.swarm.service.name": "shop_web" } }));
    const { at } = await open("/service/shop_web", two);
    expect(at()).toBe("/service/shop_web");
    expect(shown.app?.copies).toHaveLength(2);

    expect((await open("/service/nothing", [container("x")])).at()).toBe("/service/nothing");
    expect(shown.app).toBeUndefined();
  });

  const pod = (name: string, inPod: string) =>
    container(`shop:${name}:${inPod}`, {
      name: `${name}/${inPod}`,
      labels: {
        namespace: "shop",
        "@k8s.namespace": "shop",
        "@k8s.workload.kind": "Deployment",
        "@k8s.workload.name": "api",
        "owner.kind": "Deployment",
        "owner.name": "api",
      },
    });

  test("of a workload goes to its app, unless its pods hold several", async () => {
    const owner = `/owner/${encodeURIComponent("Deployment~shop~api")}`;
    expect((await open(owner, [pod("p1", "api"), pod("p2", "api")])).at()).toBe("/app/k8s/shop/api");

    expect((await open(owner, [pod("p1", "api"), pod("p1", "proxy")])).at()).toBe(owner);
    expect(shown.app).toMatchObject({ name: "Deployment/api", group: { whole: true } });
  });
});
