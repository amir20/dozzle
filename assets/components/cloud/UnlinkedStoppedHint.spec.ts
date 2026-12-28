/**
 * @vitest-environment jsdom
 */
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import type { Container } from "@/models/Container";
import UnlinkedStoppedHint from "./UnlinkedStoppedHint.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [] },
  withBase: (p: string) => p,
}));

async function render(inspect: object | number, state = "exited") {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      typeof inspect === "number" ? new Response("", { status: inspect }) : new Response(JSON.stringify(inspect)),
    ),
  );
  const wrapper = mount(UnlinkedStoppedHint, {
    props: { container: { id: "c1", name: "db", host: "local", state } as Container },
    global: {
      plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
      stubs: { RouterLink: { template: "<a><slot /></a>" } },
    },
  });
  await flushPromises();
  return {
    wrapper,
    crash: () => wrapper.find("[data-testid=ask-crash]").exists(),
    plain: () => wrapper.find("[data-testid=stats-connect]").exists(),
  };
}

beforeEach(() => localStorage.clear());
afterEach(() => vi.unstubAllGlobals());

describe("<UnlinkedStoppedHint />", () => {
  test.each([
    ["a non-zero exit", { exitCode: 1, oomKilled: false }],
    ["an OOM kill, though 137 alone is a normal stop", { exitCode: 137, oomKilled: true }],
  ])("offers the cause after %s", async (_, inspect) => {
    const { crash, plain } = await render(inspect);
    expect([crash(), plain()]).toEqual([true, false]);
  });

  test.each([0, 130, 137, 143])("exit %i was on purpose, so it isn't called a crash", async (exitCode) => {
    const { crash, plain } = await render({ exitCode, oomKilled: false });
    expect([crash(), plain()]).toEqual([false, true]);
  });

  test("an unknown exit isn't called a crash", async () => {
    const { crash, plain } = await render(404);
    expect([crash(), plain()]).toEqual([false, true]);
  });

  test("dismissed, it stays away", async () => {
    const first = await render({ exitCode: 1, oomKilled: false });
    await first.wrapper.findAll("button")[1].trigger("click");
    expect(first.crash()).toBe(false);
    expect((await render({ exitCode: 1, oomKilled: false })).crash()).toBe(false);
  });
});
