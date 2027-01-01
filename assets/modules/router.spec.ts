/**
 * @vitest-environment jsdom
 */
import { describe, expect, test, vi } from "vitest";
import { flushPromises } from "@vue/test-utils";
import type { App } from "vue";
import { createRouter, createMemoryHistory } from "vue-router";
import { install, prefetchRoutes, router } from "./router";

const page = () => ({ template: "<div/>" });

describe("prefetchRoutes", () => {
  test("imports every lazily loaded page", async () => {
    const home = vi.fn().mockResolvedValue(page());
    const settings = vi.fn().mockResolvedValue(page());
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: "/", component: home },
        { path: "/settings", component: settings },
      ],
    });

    await prefetchRoutes(router);

    expect(home).toHaveBeenCalledOnce();
    expect(settings).toHaveBeenCalledOnce();
  });

  test("imports one page at a time", async () => {
    let arrived = () => {};
    const first = vi.fn(() => new Promise<ReturnType<typeof page>>((resolve) => (arrived = () => resolve(page()))));
    const second = vi.fn().mockResolvedValue(page());
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: "/", component: first },
        { path: "/settings", component: second },
      ],
    });

    const done = prefetchRoutes(router);
    await flushPromises();
    expect(first).toHaveBeenCalledOnce();
    expect(second).not.toHaveBeenCalled();

    arrived();
    await done;
    expect(second).toHaveBeenCalledOnce();
  });

  test("leaves eagerly bundled pages alone and survives a failed chunk", async () => {
    const broken = vi.fn().mockRejectedValue(new Error("Failed to fetch dynamically imported module"));
    const after = vi.fn().mockResolvedValue(page());
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: "/", component: page() },
        { path: "/broken", component: broken },
        { path: "/after", component: after },
      ],
    });

    await prefetchRoutes(router);
    expect(broken).toHaveBeenCalledOnce();
    expect(after).toHaveBeenCalledOnce();
  });
});

test("the other pages wait until the one being opened has loaded", async () => {
  const idle = vi.fn();
  vi.stubGlobal("requestIdleCallback", idle);
  let opened = () => {};
  vi.spyOn(router, "isReady").mockReturnValue(new Promise((resolve) => (opened = resolve)));

  install({ use: () => {} } as unknown as App);
  await flushPromises();
  expect(idle).not.toHaveBeenCalled();

  opened();
  await flushPromises();
  expect(idle).toHaveBeenCalledOnce();
  vi.unstubAllGlobals();
});
