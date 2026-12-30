/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { effectScope, type EffectScope } from "vue";
import { useVisibleArea } from "./visibleArea";

const visible = () =>
  ["--visible-top", "--visible-height"].map((n) => document.documentElement.style.getPropertyValue(n));

describe("useVisibleArea", () => {
  let scope: EffectScope;
  const viewport = Object.assign(new EventTarget(), { scale: 1, offsetTop: 0, height: 951 });
  const change = (to: Partial<typeof viewport>) => {
    Object.assign(viewport, to);
    viewport.dispatchEvent(new Event("resize"));
  };

  beforeEach(() => {
    vi.stubGlobal("visualViewport", viewport);
    scope = effectScope();
    scope.run(() => useVisibleArea());
  });

  afterEach(() => {
    scope.stop();
    vi.unstubAllGlobals();
  });

  it("follows the keyboard and ignores pinch zoom", () => {
    expect(visible()).toEqual(["", ""]);
    change({ offsetTop: 20, height: 450 });
    expect(visible()).toEqual(["20px", "450px"]);
    change({ scale: 2, height: 300 });
    expect(visible()).toEqual(["", ""]);
  });
});
