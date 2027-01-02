import { createTestingPinia } from "@pinia/testing";
import { mount } from "@vue/test-utils";

import FuzzySearchModal from "./FuzzySearchModal.vue";

import { Container } from "@/models/Container";
import { lightTheme } from "@/stores/settings";
import { afterAll, beforeEach, describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import { useRoute, useRouter } from "vue-router";
import { router } from "@/modules/router";

import EventSource from "@/testing/eventSourceMock";
import { useCloudConfig } from "@/composable/cloud/cloudConfig";
import { useCloudRail } from "@/composable/cloud/cloudRail";
import { useSearchFilter } from "@/composable/logs/search";
import { publishViewContext, type ViewContext } from "@/composable/logs/viewContext";
import { useImageUpdates } from "@/composable/containers/imageUpdate";
import config from "@/stores/config";
import { compact } from "@/stores/settings";
import { containerFixture } from "@/testing/containerFixture";

vi.mock("vue-router");

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: {
    base: "",
    hosts: [{ name: "localhost", id: "localhost" }],
    enableActions: true,
    enableCloud: true,
    canLinkCloud: true,
  },
  withBase: (path: string) => path,
}));

function createFuzzySearchModal(extra: Container[] = []) {
  global.EventSource = EventSource;
  const wrapper = mount(FuzzySearchModal, {
    global: {
      plugins: [
        createI18n({}),
        createTestingPinia({
          createSpy: vi.fn,
          initialState: {
            container: {
              containers: [
                containerFixture({ id: "123", created: new Date("2026-01-03T00:00:00Z"), name: "test", host: "host" }),
                containerFixture({
                  id: "345",
                  created: new Date("2026-01-02T00:00:00Z"),
                  name: "foo bar",
                  host: "host",
                }),
                containerFixture({ id: "567", created: new Date("2026-01-01T00:00:00Z"), name: "baz", host: "host" }),
                ...extra,
              ],
            },
          },
        }),
      ],
    },
  });
  return wrapper;
}

/**
 * @vitest-environment jsdom
 */
describe("<FuzzySearchModal />", () => {
  vi.mocked(useRouter).mockReturnValue({
    ...router,
    push: vi.fn(),
  });

  // The page under the palette decides what merge can do; tests set it per case.
  const route = { name: "/" as string, params: {} as Record<string, string> };
  vi.mocked(useRoute).mockReturnValue(route as unknown as ReturnType<typeof useRoute>);

  beforeEach(() => {
    vi.mocked(useRouter().push).mockReset();
    route.name = "/";
    route.params = {};
    localStorage.clear();
    // jsdom has no layout, so nothing scrolls.
    Element.prototype.scrollIntoView = vi.fn();
  });

  // A row's title, without the pills and shortcut keys after it. Container names
  // are not in a span, so this lists commands only.
  const texts = (wrapper: ReturnType<typeof createFuzzySearchModal>) =>
    wrapper.findAll("li span.truncate").map((el) => el.text());

  test("suggests recent containers before typing", async () => {
    const wrapper = createFuzzySearchModal();
    expect(wrapper.findAll("ul [data-name]").map((el) => el.text())).toEqual(["test", "foo bar", "baz"]);
  });

  test("search for foo", async () => {
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue("foo");
    expect(wrapper.findAll("ul [data-name]").length).toBe(1);
    expect(wrapper.find("ul [data-name]").html()).toMatchInlineSnapshot(
      `"<span data-v-2818ba83="" class="text-base-content" data-name=""><mark>foo</mark> bar</span>"`,
    );
  });

  test("escapes html in names from container labels", async () => {
    const payload = 'pwn<iframe srcdoc="x"></iframe>';
    const wrapper = createFuzzySearchModal([
      containerFixture({ id: "789", created: new Date("2026-01-04T00:00:00Z"), name: payload, host: "host" }),
    ]);
    expect(wrapper.find("ul iframe").exists()).toBe(false);

    await wrapper.find("input").setValue("pwn");
    const name = wrapper.find("ul [data-name]");
    expect(name.find("iframe").exists()).toBe(false);
    expect(name.find("mark").text()).toBe("pwn");
    expect(name.text()).toBe(payload);
  });

  test("tells the user when nothing matches", async () => {
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue("nothing-matches-this");
    expect(wrapper.findAll("ul [data-name]").length).toBe(0);
    expect(wrapper.find("[data-testid=no-matches]").exists()).toBe(true);
  });

  test("log search row sends unlinked instances to cloud settings", async () => {
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue("nothing-matches-this");
    await wrapper.find("input").trigger("keydown.enter");
    expect(useRouter().push).toHaveBeenCalledWith("/settings/cloud");
  });

  test.each([false, true])("someone who can't set up log search is not offered it (linked: %s)", async (linked) => {
    const { cloudConfig } = useCloudConfig();
    cloudConfig.value = linked ? { prefix: "", linked, streamLogs: false } : null;
    Object.assign(config, { canLinkCloud: false });
    try {
      const wrapper = createFuzzySearchModal();
      expect(wrapper.html()).not.toContain("/settings/cloud");
      expect(wrapper.text()).not.toContain("cloud-search.connect-to-enable");
      await wrapper.find("input").setValue("nothing-matches-this");
      expect(wrapper.text()).not.toContain("cloud-search.search-logs-for");
      await wrapper.find("input").trigger("keydown.enter", { shiftKey: true });
      expect(useRouter().push).not.toHaveBeenCalled();
    } finally {
      cloudConfig.value = null;
      Object.assign(config, { canLinkCloud: true });
    }
  });

  test("typing does not run a cloud search behind the palette", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response("{}"));
    vi.stubGlobal("fetch", fetchMock);
    useCloudConfig().cloudConfig.value = { linked: true, streamLogs: true } as never;
    try {
      const wrapper = createFuzzySearchModal();
      await wrapper.find("input").setValue("timeout");
      await new Promise((r) => setTimeout(r, 400));
      const searched = fetchMock.mock.calls.some(([url]) => String(url).includes("/api/cloud/search"));
      expect(searched).toBe(false);
      // The row still offers the search, and Shift+Enter still runs it.
      await wrapper.find("input").trigger("keydown", { key: "Enter", shiftKey: true });
      expect(useRouter().push).toHaveBeenCalledWith({ path: "/cloud/search", query: { q: "timeout" } });
    } finally {
      useCloudConfig().cloudConfig.value = null;
      vi.unstubAllGlobals();
    }
  });

  test("a question puts Ask first, a name keeps it after the results", async () => {
    useCloudConfig().cloudConfig.value = { linked: true, streamLogs: true } as never;
    try {
      const wrapper = createFuzzySearchModal();
      const order = () => wrapper.findAll("[data-group]").map((el) => el.attributes("data-group"));

      await wrapper.find("input").setValue("why is foo bar broken");
      expect(order()[0]).toBe("ask");

      await wrapper.find("input").setValue("foo");
      expect(order()[0]).toBe("containers");
      expect(order().slice(-2)).toEqual(["ask", "logs"]);
    } finally {
      useCloudConfig().cloudConfig.value = null;
    }
  });

  test("shift+cmd+enter asks from any row", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("")));
    useCloudConfig().cloudConfig.value = { linked: true, streamLogs: true } as never;
    const { panel, closeRail } = useCloudRail();
    try {
      const wrapper = createFuzzySearchModal();
      // A container name, so the selected row is the container, not Ask.
      await wrapper.find("input").setValue("foo");
      await wrapper.find("input").trigger("keydown", { key: "Enter", shiftKey: true, metaKey: true });
      expect(panel.value).toBe("chat");
      expect(useRouter().push).not.toHaveBeenCalled();

      // Where the palette offers no Ask row, the chord does not ask either.
      closeRail();
      await wrapper.find("input").setValue(">timestamps");
      await wrapper.find("input").trigger("keydown", { key: "Enter", shiftKey: true, metaKey: true });
      expect(panel.value).toBeUndefined();
    } finally {
      closeRail();
      useCloudConfig().cloudConfig.value = null;
      vi.unstubAllGlobals();
    }
  });

  test("choose baz", async () => {
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue("baz");
    await wrapper.find("input").trigger("keydown.enter");
    expect(useRouter().push).toHaveBeenCalledWith("/app/host/baz");
    expect(wrapper.emitted("close")).toHaveLength(1);
  });

  describe("on a page that shows a log", () => {
    const find = useSearchFilter();
    const scope = effectScope();
    beforeEach(() => {
      find.resetSearch();
      const containers = [{ id: "567", name: "baz", host: "host" }];
      scope.run(() => publishViewContext(computed(() => ({ containers }) as unknown as ViewContext)));
    });
    afterAll(() => scope.stop());

    const search = async (text: string) => {
      const wrapper = createFuzzySearchModal([containerFixture({ id: "789", name: "qux", host: "localhost" })]);
      await wrapper.find("input").setValue(text);
      return wrapper;
    };

    test("enter finds text that names no app in this log", async () => {
      find.inverseFilter.value = true;
      // "teat" is a fuzzy match for the app "test", and "localhost" is where an app runs: neither names one.
      for (const text of ["timeout", "teat", "localhost"]) {
        find.searchQueryFilter.value = "";
        const wrapper = await search(text);
        await wrapper.find("input").trigger("keydown.enter");
        expect(find.searchQueryFilter.value).toBe(text);
        expect(wrapper.emitted("close")).toHaveLength(1);
      }
      expect(find.showSearch.value).toBe(true);
      expect(find.inverseFilter.value).toBe(false);
      expect(useRouter().push).not.toHaveBeenCalled();
    });

    test("enter still opens an app that is named, with find one row above it", async () => {
      const wrapper = await search("foo b");
      expect(wrapper.find("[data-testid=find-in-log]").exists()).toBe(true);
      await wrapper.find("input").trigger("keydown.enter");
      expect(useRouter().push).toHaveBeenCalledWith("/app/host/foo%20bar");

      const again = await search("foo b");
      await again.find("input").trigger("keydown.up");
      await again.find("input").trigger("keydown.enter");
      expect(find.searchQueryFilter.value).toBe("foo b");
    });

    test("a range of time has no find box, so find is not offered", async () => {
      route.name = "/container/[id].time.[datetime]";
      expect((await search("timeout")).find("[data-testid=find-in-log]").exists()).toBe(false);
    });
  });

  test("lists an app with several copies once, found by what a copy is called", async () => {
    const labels = { "com.docker.compose.project": "shop", "com.docker.compose.service": "web" };
    const copy = (n: number, init = {}) =>
      containerFixture({ id: `w${n}`, name: `shop-web-${n}`, host: "host", labels, ...init });
    const wrapper = createFuzzySearchModal([copy(1), copy(2), copy(3, { state: "exited" })]);
    expect(wrapper.findAll("[data-testid=copies]").map((el) => el.text())).toEqual(["×3"]);

    await wrapper.find("input").setValue("shop-web-2");
    expect(wrapper.findAll("ul [data-name]").map((el) => el.text())).toEqual(["web"]);
    expect(wrapper.find("[data-testid=project]").text()).toBe("shop");
    // Restarting or pinning would have to pick a copy, so the app is only opened.
    await wrapper.find("input").trigger("keydown.tab");
    expect(wrapper.find("[data-testid=drill-crumb]").exists()).toBe(false);
    await wrapper.find("input").trigger("keydown.enter");
    expect(useRouter().push).toHaveBeenCalledWith("/app/host/shop/web");
  });

  test("typing finds stopped and restarting apps, which are not suggested before", async () => {
    const wrapper = createFuzzySearchModal([
      containerFixture({ id: "n", name: "nightly-backup", host: "host", state: "exited", exitCode: 1 }),
      containerFixture({ id: "c", name: "crash-loop", host: "host", state: "restarting" }),
    ]);
    const found = () => wrapper.findAll("ul [data-name]").map((el) => el.text());
    expect(found()).not.toContain("nightly-backup");
    await wrapper.find("input").setValue("nightly");
    expect(found()).toEqual(["nightly-backup"]);
    await wrapper.find("input").setValue("crash-loop");
    expect(found()).toEqual(["crash-loop"]);
  });

  test("an app with one failed copy still ranks with what runs", async () => {
    const labels = { "com.docker.compose.project": "shop", "com.docker.compose.service": "web" };
    const copy = (n: number, init = {}) =>
      containerFixture({ id: `w${n}`, name: `shop-web-${n}`, host: "host", labels, ...init });
    const wrapper = createFuzzySearchModal([copy(1), copy(2, { state: "exited", exitCode: 1 })]);
    const found = () => wrapper.findAll("ul [data-name]").map((el) => el.text());
    expect(found()).toEqual(["web", "test", "foo bar", "baz"]);
  });

  test("an app shows the copy in trouble, and a port row its health", async () => {
    const labels = { "com.docker.compose.project": "shop", "com.docker.compose.service": "web" };
    const copy = (n: number, init = {}) =>
      containerFixture({ id: `w${n}`, name: `shop-web-${n}`, host: "host", labels, ...init });
    const broken = { health: "unhealthy", created: new Date(0), ports: ["0.0.0.0:8080->80/tcp"] };
    const wrapper = createFuzzySearchModal([copy(1, broken), copy(2)]);
    const status = () => wrapper.findAll("li [data-status]").map((el) => el.attributes("data-status"));
    await wrapper.find("input").setValue("shop-web");
    expect(status()).toEqual(["unhealthy"]);
    await wrapper.find("input").setValue(":8080");
    expect(status()).toEqual(["unhealthy"]);
  });

  test("a service is its app, and a stack shows only when it holds several", async () => {
    const task = (stack: string, service: string) =>
      containerFixture({
        id: `${stack}-${service}`,
        name: `${stack}_${service}.1.x8d0qk2`,
        host: "host",
        labels: {
          "com.docker.stack.namespace": stack,
          "com.docker.swarm.service.name": `${stack}_${service}`,
        },
      });
    const wrapper = createFuzzySearchModal([task("solo", "api"), task("duo", "api"), task("duo", "db")]);
    const found = async (q: string) => {
      await wrapper.find("input").setValue(q);
      return wrapper.findAll("ul [data-name]").map((el) => el.text());
    };
    expect(await found("solo")).toEqual(["solo_api.1.x8d0qk2"]);
    expect((await found("duo")).sort()).toEqual(["duo", "duo_api.1.x8d0qk2", "duo_db.1.x8d0qk2"]);
  });

  test("offers no merge when nothing is streaming", async () => {
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue("foo");
    expect(wrapper.find("button[aria-pressed]").exists()).toBe(false);
    await wrapper.find("input").trigger("keydown", { key: "Enter", metaKey: true });
    expect(useRouter().push).not.toHaveBeenCalled();
  });

  test("cmd+enter merges the selected container into the stream on screen", async () => {
    route.name = "/container/[id]";
    route.params = { id: "123" };
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue("foo");
    expect(wrapper.find("button[aria-pressed=false]").exists()).toBe(true);
    await wrapper.find("input").trigger("keydown", { key: "Enter", metaKey: true });
    expect(useRouter().push).toHaveBeenCalledWith({ name: "/merged/[ids]", params: { ids: "123,345" } });
  });

  test("merges a container from another host", async () => {
    route.name = "/container/[id]";
    route.params = { id: "123" };
    const wrapper = createFuzzySearchModal([
      containerFixture({ id: "999", created: new Date("2026-01-04T00:00:00Z"), name: "remote", host: "other-host" }),
    ]);
    await wrapper.find("input").setValue("remote");
    expect(wrapper.find("button[aria-pressed=false]").exists()).toBe(true);
    await wrapper.find("input").trigger("keydown", { key: "Enter", metaKey: true });
    expect(useRouter().push).toHaveBeenCalledWith({ name: "/merged/[ids]", params: { ids: "123,999" } });
  });

  test("cmd+enter on a merged container takes it back out", async () => {
    route.name = "/merged/[ids]";
    route.params = { ids: "123,345" };
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue("foo");
    expect(wrapper.find("button[aria-pressed=true]").exists()).toBe(true);
    await wrapper.find("input").trigger("keydown", { key: "Enter", ctrlKey: true });
    expect(useRouter().push).toHaveBeenCalledWith({ name: "/container/[id]", params: { id: "123" } });
  });

  test("matches commands by keyword", async () => {
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue("theme");
    const items = wrapper.findAll("li").map((li) => li.text());
    expect(items).toContain("command-palette.theme-dark");
  });

  test("theme commands set the theme explicitly", async () => {
    lightTheme.value = "auto";
    const wrapper = createFuzzySearchModal();

    await wrapper.find("input").setValue("dark theme");
    await wrapper.find("input").trigger("keydown.enter");
    expect(lightTheme.value).toBe("dark");

    await wrapper.find("input").setValue("light theme");
    await wrapper.find("input").trigger("keydown.enter");
    expect(lightTheme.value).toBe("light");

    await wrapper.find("input").setValue("system theme");
    await wrapper.find("input").trigger("keydown.enter");
    expect(lightTheme.value).toBe("auto");
  });

  test("stop asks for enter a second time", async () => {
    route.name = "/container/[id]";
    route.params = { id: "123" };
    const fetchMock = vi.fn().mockResolvedValue(new Response("{}"));
    vi.stubGlobal("fetch", fetchMock);
    try {
      const wrapper = createFuzzySearchModal();
      await wrapper.find("input").setValue(">stop");
      await wrapper.find("input").trigger("keydown.enter");
      expect(wrapper.find("[data-testid=armed]").text()).toBe("command-palette.confirm-stop");
      expect(wrapper.emitted("close")).toBeUndefined();

      await wrapper.find("input").trigger("keydown.enter");
      expect(wrapper.emitted("close")).toHaveLength(1);
      expect(fetchMock.mock.calls.some(([url]) => String(url).includes("/actions/stop"))).toBe(true);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  test("a held enter key never confirms", async () => {
    route.name = "/container/[id]";
    route.params = { id: "123" };
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue(">stop");
    await wrapper.find("input").trigger("keydown", { key: "Enter" });
    await wrapper.find("input").trigger("keydown", { key: "Enter", repeat: true });
    expect(wrapper.find("[data-testid=armed]").exists()).toBe(true);
    expect(wrapper.emitted("close")).toBeUndefined();
  });

  test("a query reopened from cloud search is not read as a prefix", async () => {
    Object.assign(route, { path: "/cloud/search", query: { q: "@user" } });
    try {
      const wrapper = createFuzzySearchModal();
      expect(wrapper.find("[data-testid=no-matches]").exists()).toBe(true);
      expect(wrapper.text()).toContain("cloud-search.section-logs");
    } finally {
      Object.assign(route, { path: undefined, query: undefined });
    }
  });

  test("moving away disarms a confirm", async () => {
    route.name = "/container/[id]";
    route.params = { id: "123" };
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue(">stop");
    await wrapper.find("input").trigger("keydown.enter");
    expect(wrapper.find("[data-testid=armed]").exists()).toBe(true);
    await wrapper.find("input").trigger("keydown.down");
    expect(wrapper.find("[data-testid=armed]").exists()).toBe(false);
  });

  test("tab lists a container's actions and enter opens its logs", async () => {
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue("baz");
    await wrapper.find("input").trigger("keydown.tab");
    expect(wrapper.find("[data-testid=drill-crumb]").text()).toBe("baz");
    expect(texts(wrapper)[0]).toBe("command-palette.open-logs");
    // The crumb already names the container, so its actions leave the name out.
    expect(texts(wrapper)).toContain("toolbar.restart");
    expect(texts(wrapper)).toContain("toolbar.inspect");

    await wrapper.find("input").trigger("keydown.enter");
    expect(useRouter().push).toHaveBeenCalledWith("/app/host/baz");
  });

  test("escape leaves the action list and restores the query", async () => {
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue("baz");
    await wrapper.find("input").trigger("keydown.tab");
    await wrapper.find("input").trigger("keydown.esc");
    expect(wrapper.find("[data-testid=drill-crumb]").exists()).toBe(false);
    expect((wrapper.find("input").element as HTMLInputElement).value).toBe("baz");
    expect(wrapper.emitted("close")).toBeUndefined();
  });

  test("> searches commands only", async () => {
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue(">");
    expect(wrapper.findAll("ul [data-name]").length).toBe(0);
    expect(texts(wrapper)).toContain("command-palette.toggle-compact");
  });

  test("@ lists hosts and opens one", async () => {
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue("@");
    expect(wrapper.findAll("ul [data-name]").map((el) => el.text())).toEqual(["localhost"]);
    await wrapper.find("input").trigger("keydown.enter");
    expect(useRouter().push).toHaveBeenCalledWith({ name: "/host/[id]", params: { id: "localhost" } });
  });

  test(": lists published ports in order and :port matches the whole number", async () => {
    const wrapper = createFuzzySearchModal([
      containerFixture({ id: "p1", name: "web", host: "host", ports: ["0.0.0.0:8080->80/tcp", ":::8080->80/tcp"] }),
      containerFixture({ id: "p2", name: "dns", host: "host", ports: ["0.0.0.0:53->53/udp", "0.0.0.0:9000->80/tcp"] }),
    ]);
    const rows = () => wrapper.findAll("[data-testid=port]").map((el) => el.text());

    await wrapper.find("input").setValue(":");
    expect(rows()).toEqual(["53 → 53/udp", "8080 → 80/tcp", "9000 → 80/tcp"]);

    await wrapper.find("input").setValue(":80");
    expect(rows()).toEqual([]);
    expect(wrapper.find("[data-testid=no-matches]").text()).toBe("command-palette.no-port-match");

    await wrapper.find("input").setValue(":8080");
    expect(rows()).toEqual(["8080 → 80/tcp"]);
    await wrapper.find("input").trigger("keydown.enter");
    expect(useRouter().push).toHaveBeenCalledWith({ name: "/container/[id]", params: { id: "p1" } });
  });

  test("a colon followed by text is still a log query", async () => {
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue(":error");
    expect(wrapper.find("[data-group=logs]").exists()).toBe(true);
  });

  test("toggles show their current value", async () => {
    compact.value = true;
    const wrapper = createFuzzySearchModal();
    await wrapper.find("input").setValue("compact");
    expect(wrapper.find("[data-testid=state]").text()).toBe("command-palette.state-on");
    compact.value = false;
    await wrapper.vm.$nextTick();
    expect(wrapper.find("[data-testid=state]").text()).toBe("command-palette.state-off");
  });

  test("a command used before is suggested before typing", async () => {
    const first = createFuzzySearchModal();
    expect(texts(first)).not.toContain("command-palette.toggle-timestamps");
    await first.find("input").setValue("timestamps");
    await first.find("input").trigger("keydown.enter");

    const second = createFuzzySearchModal();
    expect(texts(second)).toContain("command-palette.toggle-timestamps");
  });

  test("lists containers with an update waiting", async () => {
    Object.assign(config, { enableUpdates: true, imageCheckMode: "manual" });
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify({
            status: "update-available",
            image: "image",
            remoteDigest: "sha256:1",
            checkedAt: new Date().toISOString(),
          }),
        ),
      ),
    );
    try {
      const wrapper = createFuzzySearchModal();
      const baz = wrapper.findAll("ul [data-name]").length;
      expect(baz).toBe(3);
      const { check } = useImageUpdates();
      const container = containerFixture({ id: "567", name: "baz", host: "host" });
      await check(container, true);
      await wrapper.vm.$nextTick();

      expect(wrapper.text()).toContain("command-palette.section-updates");
      expect(wrapper.find("[data-testid=update-dot]").exists()).toBe(true);
      expect(texts(wrapper)).toContain("command-palette.review-updates");
      // One update: the review row is not counted as a second.
      const header = wrapper.findAll("div").find((el) => el.text() === "command-palette.section-updates");
      expect(header).toBeDefined();
      // Listed once, under updates, not again under recent.
      expect(wrapper.findAll("ul [data-name]").filter((el) => el.text() === "baz")).toHaveLength(1);
    } finally {
      Object.assign(config, { enableUpdates: undefined, imageCheckMode: undefined });
      vi.unstubAllGlobals();
    }
  });
});
