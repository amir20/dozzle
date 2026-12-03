/**
 * @vitest-environment jsdom
 */
import { describe, expect, test, vi } from "vitest";
import { effectScope, ref } from "vue";
import { useAnchoredPopover, type PopoverPlacement } from "./popover";

/**
 * jsdom ships no popover API, so the panel is a stand-in that models the parts
 * this composable leans on: showPopover throwing when already open, and
 * `beforetoggle` firing synchronously from inside the call.
 *
 * `toggle` is deliberately NOT fired. The browser delivers it on a rendering
 * update, which is exactly the delivery a document that is not rendering never
 * gets, and the reveal has to survive that.
 */
function fakePanel(onBeforeToggle: (e: ToggleEvent) => void) {
  const el = document.createElement("div");
  let open = false;
  Object.assign(el, {
    showPopover() {
      if (open) throw new DOMException("already open", "InvalidStateError");
      onBeforeToggle({ oldState: "closed", newState: "open" } as ToggleEvent);
      open = true;
    },
    hidePopover() {
      open = false;
    },
  });
  const matches = el.matches.bind(el);
  el.matches = ((selector: string) =>
    selector === ":popover-open" ? open : matches(selector)) as HTMLElement["matches"];
  document.body.append(el);
  return el;
}

function withPopover(
  fn: (api: ReturnType<typeof useAnchoredPopover>, panel: HTMLElement) => void,
  { placement, dir }: { placement?: PopoverPlacement; dir?: "ltr" | "rtl" } = {},
) {
  const scope = effectScope();
  const anchorEl = document.createElement("div");
  if (dir) anchorEl.dir = dir;
  document.body.append(anchorEl);
  // A 40x20 trigger at (300, 100), and a 100x50 panel, in a 1024x768 jsdom window.
  anchorEl.getBoundingClientRect = () =>
    ({ left: 300, right: 340, top: 100, bottom: 120, width: 40, height: 20 }) as DOMRect;
  const anchor = ref<HTMLElement | null>(anchorEl);
  const panel = ref<HTMLElement | null>(null);
  const api = scope.run(() => useAnchoredPopover(anchor, panel, { placement: () => placement ?? "bottom-start" }))!;
  panel.value = fakePanel(api.onBeforeToggle);
  Object.defineProperty(panel.value, "offsetWidth", { value: 100 });
  Object.defineProperty(panel.value, "offsetHeight", { value: 50 });
  try {
    fn(api, panel.value);
  } finally {
    scope.stop();
  }
}

describe("useAnchoredPopover", () => {
  test("reveals the panel without waiting for a toggle event", () => {
    withPopover(({ show }, panel) => {
      show();
      expect(panel.matches(":popover-open")).toBe(true);
      // Hidden by beforeToggle for the unmeasurable first pass, cleared again
      // by the time show() returns.
      expect(panel.style.visibility).toBe("");
    });
  });

  test("a missed toggle event does not wedge it shut", () => {
    withPopover(({ show, hide }, panel) => {
      show();
      hide();
      expect(panel.matches(":popover-open")).toBe(false);
      show();
      expect(panel.matches(":popover-open")).toBe(true);
      expect(panel.style.visibility).toBe("");
    });
  });

  test("a click in the first moments after page load still opens it", () => {
    // performance.now() counts from navigation, and a login lands on a fresh page.
    const now = vi.spyOn(performance, "now").mockReturnValue(120);
    try {
      withPopover(({ toggle }, panel) => {
        toggle();
        expect(panel.matches(":popover-open")).toBe(true);
      });
    } finally {
      now.mockRestore();
    }
  });

  test("a toggle right after closing is still ignored", () => {
    const now = vi.spyOn(performance, "now").mockReturnValue(5_000);
    try {
      withPopover(({ show, hide, toggle }, panel) => {
        show();
        hide();
        now.mockReturnValue(5_100);
        toggle();
        expect(panel.matches(":popover-open")).toBe(false);
      });
    } finally {
      now.mockRestore();
    }
  });

  test("show on an already open panel is a no-op rather than a throw", () => {
    withPopover(({ show }, panel) => {
      show();
      expect(() => show()).not.toThrow();
      expect(panel.matches(":popover-open")).toBe(true);
    });
  });

  test.each([
    ["bottom-start", "ltr", "300px"],
    ["bottom-end", "ltr", "240px"],
    ["right-start", "ltr", "344px"],
    // Mirrored: start lines up with the trigger's right edge, and "right" opens leftward.
    ["bottom-start", "rtl", "240px"],
    ["bottom-end", "rtl", "300px"],
    ["right-start", "rtl", "196px"],
  ] as const)("places %s under dir=%s at left %s", (placement, dir, left) => {
    withPopover(
      ({ show }, panel) => {
        show();
        expect(panel.style.left).toBe(left);
      },
      { placement, dir },
    );
  });
});
