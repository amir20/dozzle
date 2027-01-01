/**
 * @vitest-environment jsdom
 */
import { enableAutoUnmount, flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { createPinia, defineStore } from "pinia";
import { createI18n } from "vue-i18n";
import SetupWizard from "./SetupWizard.vue";
import type { SetupStatus } from "@/composable/setup/setup";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: {
    base: "",
    hosts: [],
    mode: "server",
    authProvider: "none",
    enableCloud: true,
    canLinkCloud: true,
    cloudUrl: "https://cloud.test",
  },
  withBase: (path: string) => path,
}));

const { push } = vi.hoisted(() => ({ push: vi.fn() }));
vi.mock("vue-router/auto", async (original) => ({
  ...(await original<object>()),
  useRoute: () => ({ path: "/app/web", fullPath: "/app/web?at=2026-01-01T00:00:00Z" }),
  useRouter: () => ({ push }),
}));

vi.mock("@/stores/container", () => ({
  useContainerStore: defineStore("container", () => ({ visibleContainers: ref([]) })),
}));

enableAutoUnmount(afterEach);

let server: SetupStatus;
// "GET /healthcheck" and the like, in order, with any JSON body.
let calls: string[];

beforeEach(() => {
  localStorage.clear();
  useSetup().wizardOpen.value = false;
  window.location.hash = "";
  vi.useFakeTimers();
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
    this.dispatchEvent(new Event("close"));
  };
  calls = [];
  server = {
    mode: "server",
    dataPersisted: true,
    authProvider: "none",
    usersFileExists: false,
    enableActions: false,
    enableShell: false,
    locked: { authProvider: false, enableActions: false, enableShell: false },
    pending: {},
    canRestart: true,
    windowOpen: true,
    canWrite: true,
  };
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? "GET"} ${url}${typeof init?.body === "string" ? ` ${init.body}` : ""}`);
      if (url === "/api/setup/account") server.pending.authProvider = "simple";
      if (url === "/api/setup/config") Object.assign(server.pending, JSON.parse(String(init?.body)));
      if (url === "/api/cloud/link") return new Response(JSON.stringify({ state: "s" }));
      if (url === "/api/setup") return new Response(JSON.stringify(server));
      return new Response(null, { status: 200 });
    }),
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

async function mountSetup() {
  const i18n = createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false });
  const wrapper = mount(SetupWizard, {
    global: { plugins: [i18n, createPinia()] },
  });
  await flushPromises();
  return wrapper;
}

const isOpen = (wrapper: Awaited<ReturnType<typeof mountSetup>>) =>
  (wrapper.find("dialog").element as HTMLDialogElement).open;
const posts = () => calls.filter((c) => !c.startsWith("GET") && !/profile|usage/.test(c));

async function fillIn(wrapper: Awaited<ReturnType<typeof mountSetup>>, password = "correct-horse") {
  const [login, actions] = wrapper.findAll("input[type=checkbox]");
  await actions.setValue(true);
  await login.setValue(true);
  await wrapper.find("input[autocomplete=username]").setValue("admin");
  await wrapper.find("input[type=password]").setValue(password);
}

const ACCOUNT = 'POST /api/setup/account {"username":"admin","password":"correct-horse"}';
const ACTIONS = 'PATCH /api/setup/config {"enableActions":true}';

describe("<SetupWizard />", () => {
  test("goes back to the moment the link under it points at", async () => {
    const wrapper = await mountSetup();
    useSetup().wizardOpen.value = true;
    await flushPromises();
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    expect(push).toHaveBeenCalledWith("/app/web?at=2026-01-01T00:00:00Z");
  });

  test("saves login first, restarts once, and signs in before going back to the logs", async () => {
    const wrapper = await mountSetup();
    expect(isOpen(wrapper)).toBe(true);
    await fillIn(wrapper);
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    await vi.advanceTimersByTimeAsync(3000);
    expect(posts()).toEqual([ACCOUNT, ACTIONS, "POST /api/setup/restart", "POST /api/token"]);
  });

  test("a login that would be refused saves nothing at all", async () => {
    const wrapper = await mountSetup();
    await fillIn(wrapper, "short");
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    expect(posts()).toEqual([]);
    expect(wrapper.find("input[type=password]").classes()).toContain("input-error");
  });

  test("the password can be shown, to see a typo", async () => {
    const wrapper = await mountSetup();
    await fillIn(wrapper);
    await wrapper.find("[data-testid=show-password]").trigger("click");
    expect(wrapper.find("input[autocomplete=new-password]").attributes("type")).toBe("text");
    expect(posts()).toEqual([]);
  });

  test("a login that was saved but whose answer was lost still gets its restart on retry", async () => {
    const wrapper = await mountSetup();
    await fillIn(wrapper);
    const respond = vi.mocked(fetch).getMockImplementation()!;
    vi.mocked(fetch).mockImplementation(async (url, init) => {
      const res = await respond(url, init);
      if (url === "/api/setup/account") throw new TypeError("network");
      return res;
    });
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    expect(wrapper.text()).toContain("setup.error.generic");
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    expect(posts()).toEqual([ACCOUNT, ACTIONS, "POST /api/setup/restart"]);
  });

  test("with nothing chosen it just closes", async () => {
    const wrapper = await mountSetup();
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    expect(posts()).toEqual([]);
    expect(isOpen(wrapper)).toBe(false);
  });

  test("Connect saves what was typed before it leaves the page", async () => {
    const wrapper = await mountSetup();
    await fillIn(wrapper);
    const connect = wrapper.findAll("button").find((b) => b.text() === "cloud.welcome.chat-connect")!;
    await connect.trigger("click");
    await flushPromises();
    expect(posts()).toEqual([ACCOUNT, ACTIONS, "POST /api/cloud/link"]);
    expect(readSetupResume()).toBe("cloud");
  });

  test("when Dozzle can't restart itself it stays and hands over the compose lines", async () => {
    server.canRestart = false;
    const wrapper = await mountSetup();
    await fillIn(wrapper);
    await wrapper.find("form").trigger("submit");
    await flushPromises();
    expect(isOpen(wrapper)).toBe(true);
    expect(wrapper.find("pre").text()).toContain("DOZZLE_AUTH_PROVIDER: simple");

    await wrapper.find("form").trigger("submit");
    expect(isOpen(wrapper)).toBe(false);
    expect(posts()).toEqual([ACCOUNT, ACTIONS]);
  });

  test("fixed or closed settings are read only", async () => {
    server.canWrite = false;
    server.locked.enableActions = true;
    const wrapper = await mountSetup();
    expect(wrapper.find("input").exists()).toBe(false);
    expect(wrapper.text()).toContain("setup.actions.locked");
    expect(wrapper.text()).toContain("setup.actions.window-closed-env");
  });

  test("back from a restart it stays away, unless the changes did not apply", async () => {
    writeSetupResume("restart");
    expect(isOpen(await mountSetup())).toBe(false);
    expect(readSetupResume()).toBeUndefined();

    writeSetupResume("restart");
    server.pending.authProvider = "simple";
    const wrapper = await mountSetup();
    expect(isOpen(wrapper)).toBe(true);
    expect(wrapper.text()).toContain("setup.error.generic");
  });

  test("back from a link that failed, it says so", async () => {
    writeSetupResume("cloud");
    window.location.hash = "#cloudLinkFailed";
    const wrapper = await mountSetup();
    expect(isOpen(wrapper)).toBe(true);
    expect(wrapper.text()).toContain("setup.error.generic");
    // Dropped, so the page's own notice doesn't wait behind the dialog.
    expect(window.location.hash).toBe("");
  });
});
