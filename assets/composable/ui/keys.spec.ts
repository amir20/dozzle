import { afterEach, describe, expect, it, vi } from "vitest";

// `isMac` is read once at import, so each platform gets a fresh module.
async function load(mac: boolean) {
  vi.resetModules();
  vi.doMock("@/composable/ui/media", () => ({ isMac: mac }));
  return import("./keys");
}

afterEach(() => vi.doUnmock("@/composable/ui/media"));

describe("shortcutKeys", () => {
  it("names the command key ⌘ on a Mac, in Apple's ⌥⇧⌘ order", async () => {
    const { shortcutKeys, shortcutLabel } = await load(true);
    expect(shortcutKeys({ key: "k", modifiers: ["mod"] })).toEqual(["⌘", "K"]);
    expect(shortcutKeys({ key: "l", modifiers: ["mod", "shift"] })).toEqual(["⇧", "⌘", "L"]);
    expect(shortcutKeys({ key: "↵", modifiers: ["alt"] })).toEqual(["⌥", "↵"]);
    expect(shortcutLabel({ key: "k", modifiers: ["shift", "mod"] })).toBe("⇧⌘K");
  });

  it("names it Ctrl everywhere else, in Ctrl+Alt+Shift order", async () => {
    const { shortcutKeys, shortcutLabel } = await load(false);
    expect(shortcutKeys({ key: "k", modifiers: ["mod"] })).toEqual(["Ctrl", "K"]);
    expect(shortcutKeys({ key: "l", modifiers: ["shift", "mod"] })).toEqual(["Ctrl", "Shift", "L"]);
    expect(shortcutKeys({ key: "↵", modifiers: ["alt"] })).toEqual(["Alt", "↵"]);
    expect(shortcutLabel({ key: "k", modifiers: ["shift", "mod"] })).toBe("Ctrl+Shift+K");
  });

  it("leaves named keys alone and shows a bare key with no modifiers", async () => {
    const { shortcutKeys } = await load(false);
    expect(shortcutKeys({ key: "esc" })).toEqual(["esc"]);
    expect(shortcutKeys({ key: "." })).toEqual(["."]);
  });
});
