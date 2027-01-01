/**
 * @vitest-environment jsdom
 */
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, test, vi } from "vitest";
import { reactive } from "vue";
import { createI18n } from "vue-i18n";
import type { Container } from "@/models/Container";
import { useToast } from "@/composable/app/toast";
import AskWhyCrashed from "./AskWhyCrashed.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [] },
  withBase: (p: string) => p,
}));

async function render(inspect: object | number) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      typeof inspect === "number" ? new Response("", { status: inspect }) : new Response(JSON.stringify(inspect)),
    ),
  );
  const wrapper = mount(AskWhyCrashed, {
    props: { container: { id: "c1", name: "db", host: "local" } as Container },
    global: {
      plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
    },
  });
  await flushPromises();
  return wrapper;
}

afterEach(() => vi.unstubAllGlobals());

describe("<AskWhyCrashed />", () => {
  test.each([
    ["a non-zero exit", { exitCode: 1, oomKilled: false }],
    ["an OOM kill, though 137 alone is a normal stop", { exitCode: 137, oomKilled: true }],
  ])("offers the cause after %s", async (_, inspect) => {
    expect((await render(inspect)).find("[data-testid=ask-crash]").exists()).toBe(true);
  });

  test.each([0, 130, 137, 143])("exit %i was on purpose, so it isn't called a crash", async (exitCode) => {
    expect((await render({ exitCode, oomKilled: false })).find("[data-testid=ask-crash]").exists()).toBe(false);
  });

  test("a restart loop caught while it runs is asked about once it crashes, and keeps the question", async () => {
    let exitCode = 0;
    const fetch = vi.fn(async () => new Response(JSON.stringify({ exitCode, oomKilled: false })));
    vi.stubGlobal("fetch", fetch);
    const container = reactive({ id: "c1", name: "db", host: "local", state: "running" }) as Container;
    const wrapper = mount(AskWhyCrashed, {
      props: { container },
      global: {
        plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
      },
    });
    const offered = async () => {
      await flushPromises();
      return wrapper.find("[data-testid=ask-crash]").exists();
    };
    expect(await offered()).toBe(false);

    exitCode = 3;
    container.state = "restarting";
    expect(await offered()).toBe(true);

    exitCode = 0;
    container.state = "running";
    expect(await offered()).toBe(true);
    expect(fetch).toHaveBeenCalledTimes(2);
  });

  test("an unknown exit isn't called a crash", async () => {
    expect((await render(404)).find("[data-testid=ask-crash]").exists()).toBe(false);
  });

  test("says so when linking fails", async () => {
    const wrapper = await render({ exitCode: 1, oomKilled: false });
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response("", { status: 500 })),
    );
    await wrapper.find("[data-testid=ask-crash]").trigger("click");
    await flushPromises();
    expect(useToast().toasts.value.map(({ toast }) => toast.message)).toEqual(["error.something-went-wrong"]);
  });
});
