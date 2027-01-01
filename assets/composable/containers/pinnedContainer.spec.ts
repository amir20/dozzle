/**
 * @vitest-environment jsdom
 */
import { createPinia, setActivePinia } from "pinia";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { containerFixture } from "@/testing/containerFixture";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [] },
  withBase: (path: string) => path,
}));

vi.stubGlobal(
  "EventSource",
  class {
    addEventListener() {}
    close() {}
  },
);

const compose = (name: string, project = "app", service = "web") =>
  containerFixture({
    id: name,
    name,
    labels: { "com.docker.compose.project": project, "com.docker.compose.service": service },
  });

describe("pinned containers", async () => {
  const { pinnedContainers } = await import("@/composable/app/storage");
  const { isAppPinned, usePinnedContainer } = await import("./pinnedContainer");

  const { useContainerStore } = await import("@/stores/container");

  beforeEach(() => {
    setActivePinia(createPinia());
    pinnedContainers.value.clear();
  });

  test("keys a compose container by project and service, anything else by name", () => {
    expect(compose("app-web-1").pinKey).toBe("app/web");
    expect(containerFixture({ id: "x", name: "plain" }).pinKey).toBe("plain");
  });

  test("a pin survives a redeploy that renames the container", () => {
    usePinnedContainer(compose("app-web-12")).value = true;
    expect(isAppPinned(pinnedContainers.value, [compose("app-web-13")])).toBe(true);
    expect(isAppPinned(pinnedContainers.value, [compose("app-api-1", "app", "api")])).toBe(false);
  });

  test("a pin saved by name before this still matches, and unpinning clears it", () => {
    pinnedContainers.value.add("app-web-1");
    const pinned = usePinnedContainer(compose("app-web-1"));
    expect(pinned.value).toBe(true);

    pinned.value = false;
    expect(pinned.value).toBe(false);
    expect([...pinnedContainers.value]).toEqual([]);
  });

  test("a name an update gave for a moment is the pin of the app", () => {
    expect(containerFixture({ name: "web-dozzle-old-0123456789ab" }).pinKey).toBe("web");
  });

  test("a swarm service is pinned whole, whichever task or node it was pinned from", () => {
    const task = (id: string, host: string) =>
      containerFixture({
        id,
        host,
        labels: { "com.docker.swarm.service.name": "shop_api", "com.docker.stack.namespace": "shop" },
      });
    usePinnedContainer(task("old", "node-1")).value = true;
    expect([...pinnedContainers.value]).toEqual(["swarm/shop/api"]);
    expect(isAppPinned(pinnedContainers.value, [task("new", "node-2")])).toBe(true);
  });

  test("an old pin of one copy pins the app, and unpinning another copy clears it", () => {
    const copies = [compose("app-web-1"), compose("app-web-2")];
    useContainerStore().containers.push(...copies);
    pinnedContainers.value.add("app-web-2").add("app/web").add("redis");

    const pinned = usePinnedContainer(copies[0]);
    expect(pinned.value).toBe(true);
    pinned.value = false;
    expect([...pinnedContainers.value]).toEqual(["redis"]);
  });
});
