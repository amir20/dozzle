/** @vitest-environment jsdom */
import { mount } from "@vue/test-utils";
import { createPinia, setActivePinia } from "pinia";
import { expect, test, vi } from "vitest";
import { nextTick, reactive } from "vue";
import { createI18n } from "vue-i18n";
import { EventSourceMock } from "@/testing/eventSourceMock";
import { useContainerStore } from "@/stores/container";
import { containerFixture } from "@/testing/containerFixture";
import SideMenu from "./SideMenu.vue";
import SwarmMenu from "./SwarmMenu.vue";

const route = vi.hoisted(() => ({ name: "", params: {}, meta: {} }) as Record<string, unknown>);
vi.mock("vue-router", async (original) => ({ ...(await original<object>()), useRoute: () => reactive(route) }));
vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", mode: "swarm", hosts: [] },
  withBase: (path: string) => path,
}));

test("a Swarm service opens without leaving the services tab", async () => {
  vi.stubGlobal("EventSource", EventSourceMock);
  setActivePinia(createPinia());
  const store = useContainerStore();
  store.ready = true;
  store.containers = [containerFixture({ id: "1", labels: { "com.docker.swarm.service.name": "web" } })];
  const wrapper = mount(SideMenu, {
    global: {
      plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
      stubs: { Carousel: { props: ["modelValue"], template: "<p>{{ modelValue }}</p>" } },
    },
  });
  expect(wrapper.find("p").text()).toBe("swarm");

  const open = (path: string) =>
    Object.assign(reactive(route), { name: "/app/[...path]", params: { path }, meta: { menu: "host" } });
  open("swarm/web");
  await nextTick();
  expect(wrapper.find("p").text()).toBe("swarm");
  open("nas/shop/web");
  await nextTick();
  expect(wrapper.find("p").text()).toBe("host");
});

test("a service links to its app page, so its row is the active one there", () => {
  setActivePinia(createPinia());
  const store = useContainerStore();
  store.containers = [containerFixture({ id: "1", labels: { "com.docker.swarm.service.name": "web" } })];
  const NavItem = { props: ["to"], template: "<li />" };
  const wrapper = mount(SwarmMenu, {
    shallow: true,
    global: {
      plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
      renderStubDefaultSlot: true,
      stubs: { NavItem },
    },
  });
  const links = wrapper.findAllComponents(NavItem).map((item) => item.props("to"));
  expect(links).toContainEqual(store.appRoute(store.containers[0]));
});
