/**
 * @vitest-environment jsdom
 */
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import type { Container } from "@/models/Container";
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
  return wrapper.find("[data-testid=ask-crash]").exists();
}

afterEach(() => vi.unstubAllGlobals());

describe("<AskWhyCrashed />", () => {
  test.each([
    ["a non-zero exit", { exitCode: 1, oomKilled: false }],
    ["an OOM kill, though 137 alone is a normal stop", { exitCode: 137, oomKilled: true }],
  ])("offers the cause after %s", async (_, inspect) => {
    expect(await render(inspect)).toBe(true);
  });

  test.each([0, 130, 137, 143])("exit %i was on purpose, so it isn't called a crash", async (exitCode) => {
    expect(await render({ exitCode, oomKilled: false })).toBe(false);
  });

  test("an unknown exit isn't called a crash", async () => {
    expect(await render(404)).toBe(false);
  });
});
