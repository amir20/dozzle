/**
 * @vitest-environment jsdom
 */
import { mount } from "@vue/test-utils";
import { createI18n } from "vue-i18n";
import { createPinia, setActivePinia } from "pinia";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { computed, nextTick, ref } from "vue";
import AppMenu from "./AppMenu.vue";
import type { App } from "@/models/appKey";
import type { ContainerInit } from "@/models/Container";
import { appPageKey, hiddenContainers, type AppPage } from "@/composable/logs/appPage";
import { containerFixture } from "@/testing/containerFixture";
import { EventSourceMock } from "@/testing/eventSourceMock";

const { config } = vi.hoisted(() => ({
  config: {
    base: "",
    hosts: ["node-1", "node-2"].map((id) => ({ id, name: id })),
    enableActions: true,
    mode: "server",
  } as Record<string, unknown>,
}));
vi.mock("@/stores/config", () => ({ __esModule: true, default: config, withBase: (path: string) => path }));

const i18n = createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false, messages: { en: {} } });

beforeEach(() => {
  setActivePinia(createPinia());
  vi.stubGlobal("EventSource", EventSourceMock);
});
afterEach(() => {
  Object.assign(config, { enableActions: true, mode: "server" });
  vi.unstubAllGlobals();
});

const swarm = (slot: number) => ({
  "com.docker.swarm.service.id": "s",
  "com.docker.swarm.task.id": `t${slot}`,
  "com.docker.swarm.task.name": `web.${slot}.t${slot}`,
});

function mountMenu(copies: Partial<ContainerInit>[]) {
  const all = copies.map((init, i) => containerFixture({ id: `${i + 1}`, name: `shop-web-${i + 1}`, ...init }));
  const app = { key: "localhost/shop/web", path: "local/shop/web", name: "web", copies: all, all } as App;
  const hiddenCopies = ref<ReadonlySet<string>>(new Set());
  const page = { hiddenCopies, hiddenIds: computed(() => hiddenContainers(app, hiddenCopies.value)) };
  const wrapper = mount(AppMenu, {
    props: { app },
    global: {
      plugins: [i18n],
      provide: { [appPageKey as symbol]: page as unknown as AppPage },
      stubs: { RouterLink: { template: "<a><slot /></a>" }, RelativeTime: true, ContainerIcon: true },
    },
  });
  const eyes = () => wrapper.findAll("[data-testid=copy-shown]");
  const actions = async (i: number) => {
    const dots = wrapper.findAll("[data-testid=copy-actions]")[i];
    if (!dots) return [];
    await dots.trigger("click");
    return wrapper
      .findAll("[data-testid^=copy-]")
      .map((b) => b.attributes("data-testid")!.slice(5))
      .filter((id) => ["start", "stop", "restart"].includes(id));
  };
  return { wrapper, hiddenCopies, eyes, actions };
}

describe("<AppMenu /> on an app's page", () => {
  test("hides and shows copies, but never the last one shown", async () => {
    const { hiddenCopies, eyes } = mountMenu([{}, {}]);
    await eyes()[1].trigger("click");
    expect([...hiddenCopies.value]).toEqual(["shop-web-2"]);
    expect(eyes()[0].attributes("aria-disabled")).toBe("true");

    await eyes()[0].trigger("click");
    expect([...hiddenCopies.value]).toEqual(["shop-web-2"]);

    await eyes()[1].trigger("click");
    expect(hiddenCopies.value.size).toBe(0);
  });

  test("offers nothing for a single copy", () => {
    expect(mountMenu([{}]).eyes()).toHaveLength(0);
  });

  test("names the copies of a service that runs on every node by their host", () => {
    const { wrapper } = mountMenu([
      { name: "shop_agent", host: "node-1" },
      { name: "shop_agent", host: "node-2" },
    ]);
    expect(wrapper.findAll("[data-testid=copy-shown]").map((b) => b.attributes("aria-label"))).toEqual([
      "log-details.toggle-field: node-1",
      "log-details.toggle-field: node-2",
    ]);
  });

  test("lists the newest tasks an update replaced, and folds the older ones", async () => {
    const labels = (slot: number, id: string) => ({
      ...swarm(slot),
      "com.docker.swarm.task.id": id,
      "com.docker.swarm.task.name": `web.${slot}.${id}`,
    });
    const running = [1, 2].map((slot) => containerFixture({ id: `now${slot}`, labels: labels(slot, `now${slot}`) }));
    const replaced = [1, 2, 3, 4].flatMap((age) =>
      [1, 2].map((slot) => {
        const id = `${age}old${slot}`;
        const finishedAt = new Date(Date.UTC(2026, 11, 31) - (age * 10 + slot) * 60_000);
        return containerFixture({ id, labels: labels(slot, id), state: "exited", image: `shop:v${age}`, finishedAt });
      }),
    );
    const app = { key: "swarm/web", path: "swarm/web", name: "web", copies: running, all: [...replaced, ...running] };
    const wrapper = mount(AppMenu, {
      props: { app: app as App },
      global: {
        plugins: [i18n],
        stubs: { RouterLink: { template: "<a><slot /></a>" }, RelativeTime: true, ContainerIcon: true },
      },
    });
    const rows = () =>
      wrapper
        .findAll("ul ul li")
        .map((li) =>
          li
            .text()
            .match(/web\.\d|v\d/g)
            ?.join(" "),
        )
        .filter(Boolean);
    const shown = ["web.1", "web.2", "web.1 v1", "web.2 v1", "web.1 v2", "web.2 v2", "web.1 v3"];
    expect(rows()).toEqual(shown);
    await wrapper.find("[data-testid=removed-older]").trigger("click");
    expect(rows()).toEqual([...shown, "web.2 v3", "web.1 v4", "web.2 v4"]);
  });

  test("offers what the state of a copy takes", async () => {
    expect(await mountMenu([{}, {}]).actions(0)).toEqual(["restart", "stop"]);
    expect(await mountMenu([{}, { state: "exited" }]).actions(1)).toEqual(["start"]);
    expect(await mountMenu([{ labels: swarm(1) }, { labels: swarm(2) }]).actions(0)).toEqual(["stop"]);
  });

  test("offers only a restart on Kubernetes", async () => {
    config.mode = "k8s";
    const labels = { "@k8s.namespace": "shop", "owner.kind": "ReplicaSet" };
    expect(await mountMenu([{ labels }, { labels }]).actions(0)).toEqual(["restart"]);
  });

  test("offers no action to who may not act, and still hides", async () => {
    config.enableActions = false;
    const { actions, eyes } = mountMenu([{}, {}]);
    expect(await actions(0)).toEqual([]);
    expect(eyes()).toHaveLength(2);
  });

  test("asks before it stops the one copy", async () => {
    HTMLDialogElement.prototype.showModal ??= vi.fn();
    HTMLDialogElement.prototype.close ??= vi.fn();
    const fetchMock = vi.fn().mockResolvedValue({ ok: true });
    vi.stubGlobal("fetch", fetchMock);
    const { wrapper, actions } = mountMenu([{}, {}]);
    await actions(1);
    await wrapper.find("[data-testid=copy-stop]").trigger("click");
    await nextTick();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(document.querySelector("dialog ul")?.textContent?.trim()).toBe("shop-web-2");
    document.querySelector<HTMLButtonElement>("dialog button.text-error")!.click();
    expect(fetchMock).toHaveBeenCalledWith("/api/hosts/localhost/containers/2/actions/stop", expect.anything());
    wrapper.unmount();
  });
});
