/**
 * @vitest-environment jsdom
 */
import { mount } from "@vue/test-utils";
import { describe, expect, test, vi } from "vitest";
import { createI18n } from "vue-i18n";
import SearchInline from "./SearchInline.vue";

// The topbar is what Linux users see first, and it used to print ⌘K for everyone.
vi.mock("@/composable/ui/media", async () => {
  const { ref } = await import("vue");
  return { isMobile: ref(false), canHover: ref(true), isMac: false };
});
vi.mock("@/composable/app/fuzzySearch", () => ({ useFuzzySearch: () => ({ openSearch: vi.fn() }) }));
vi.mock("@/composable/cloud/cloudConfig", async () => {
  const { ref } = await import("vue");
  return { useCloudConfig: () => ({ cloudConfig: ref(undefined) }) };
});
vi.mock("@/composable/cloud/cloudRail", async () => {
  const { ref } = await import("vue");
  return { useCloudRail: () => ({ available: ref(true), panel: ref(undefined), toggleRail: vi.fn() }) };
});
vi.mock("vue-router", () => ({ useRoute: () => ({ path: "/", query: {} }) }));

describe("<SearchInline /> off a Mac", () => {
  const wrapper = mount(SearchInline, {
    global: { plugins: [createI18n({ legacy: false, missingWarn: false, fallbackWarn: false })] },
  });

  test("hints Ctrl+K for search", () => {
    const keys = wrapper
      .find('[data-testid="search"]')
      .findAll("kbd")
      .map((k) => k.text());
    expect(keys).toEqual(["Ctrl", "K"]);
  });

  test("names the chat chord with Ctrl", () => {
    expect(wrapper.find('[data-testid="search-ask"]').attributes("title")).toContain("(Ctrl+Shift+K)");
  });
});
