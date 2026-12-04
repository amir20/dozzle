import type { Ref } from "vue";

/** Logical, like CSS: "right" and "start"/"end" mirror under `dir="rtl"`. */
export type PopoverPlacement = "bottom-start" | "bottom-end" | "right-start" | "right-end";

/** Viewport breathing room kept around a panel. */
const MARGIN = 8;

/**
 * Drives a native popover panel anchored to a trigger element.
 *
 * The panel lives in the top layer, so nothing in the page can clip it: an ancestor with
 * `overflow` (the container table's rounded card, the log list's scroller) used to cut menus
 * in half. The top layer has no anchor of its own, so the panel is placed against the
 * viewport by hand. CSS anchor positioning would do this, but Firefox does not have it yet.
 */
export function useAnchoredPopover(
  anchor: Ref<HTMLElement | null>,
  panel: Ref<HTMLElement | null>,
  options: {
    placement?: () => PopoverPlacement;
    /** Space between the trigger and the panel. Hover menus want this small to cross. */
    gap?: () => number;
    /** Pinned to the bottom of the viewport by CSS, so there is nothing to place. */
    sheet?: () => boolean;
  } = {},
) {
  const isOpen = ref(false);
  // A click on the trigger of an open popover is an outside click, so the browser light
  // dismisses it before the click handler runs. Without this the menu would reopen at once
  // and never close from its own button.
  //
  // Starts at -Infinity, not 0: performance.now() counts from page load, so a 0 here read as
  // "just closed" for the first 250ms of every page and swallowed a click that early.
  let closedAt = -Infinity;

  const placement = () => options.placement?.() ?? "bottom-start";
  const gap = () => options.gap?.() ?? 4;

  function position() {
    if (!anchor.value || !panel.value) return;
    if (options.sheet?.()) {
      panel.value.style.left = "";
      panel.value.style.top = "";
      return;
    }
    const rect = anchor.value.getBoundingClientRect();
    const { offsetWidth: width, offsetHeight: height } = panel.value;

    const [side, align] = placement().split("-");
    // Placements are read in the trigger's writing direction: under `dir="rtl"`, "right"
    // opens toward the left and "start" lines up with the trigger's right edge.
    const rtl = getComputedStyle(anchor.value).direction === "rtl";
    let left: number;
    let top: number;

    if (side === "right") {
      const after = rect.right + gap();
      const before = rect.left - width - gap();
      if (rtl) left = before < MARGIN ? after : before;
      else left = after + width > window.innerWidth - MARGIN ? before : after;
      top = align === "end" ? rect.bottom - height : rect.top;
    } else {
      left = (align === "end") !== rtl ? rect.right - width : rect.left;
      top = rect.bottom + gap();
      // Flip above only when there is actually more room up there.
      if (top + height > window.innerHeight - MARGIN && rect.top > height) top = rect.top - height - gap();
    }

    const clamp = (value: number, max: number) => Math.min(Math.max(MARGIN, value), Math.max(MARGIN, max - MARGIN));
    panel.value.style.left = `${clamp(left, window.innerWidth - width)}px`;
    panel.value.style.top = `${clamp(top, window.innerHeight - height)}px`;
  }

  function onBeforeToggle(event: ToggleEvent) {
    if (event.newState !== "open" || !panel.value) return;
    // The panel is still display:none here, so it cannot be measured and this first pass can
    // only be a guess. Keeping it invisible until it is laid out avoids showing that guess.
    panel.value.style.visibility = "hidden";
    position();
  }

  /**
   * Measures the laid-out panel, puts it where it belongs and reveals it.
   *
   * Called straight after showPopover() rather than from the `toggle` event.
   * `toggle` is delivered on a rendering update, so a document that is not
   * rendering (a background tab, a throttled one) never ran this and left the
   * panel open and invisible — every hover after that was a no-op, because as
   * far as the popover was concerned it was already showing.
   */
  function reveal() {
    if (!panel.value) return;
    position();
    panel.value.style.visibility = "";
    startTracking();
  }

  function onToggle(event: ToggleEvent) {
    // The state is already ours when we opened or closed it; this matters for
    // the transitions we don't drive, above all light dismiss.
    isOpen.value = event.newState === "open";
    if (isOpen.value) reveal();
    else {
      closedAt = performance.now();
      stopTracking();
    }
  }

  function startTracking() {
    window.addEventListener("scroll", position, true);
    window.addEventListener("resize", position);
  }

  function stopTracking() {
    window.removeEventListener("scroll", position, true);
    window.removeEventListener("resize", position);
  }

  // Read off the element rather than the ref: `isOpen` only catches up on the
  // `toggle` event, and a stale `false` there would make showPopover() throw
  // for being called on an already-open popover.
  const isShowing = () => !!panel.value?.matches(":popover-open");

  const show = () => {
    if (isShowing()) return;
    panel.value?.showPopover();
    isOpen.value = true;
    reveal();
  };
  const hide = () => {
    if (!isShowing()) return;
    panel.value?.hidePopover();
    isOpen.value = false;
    closedAt = performance.now();
    stopTracking();
  };
  const toggle = () => {
    if (isShowing()) hide();
    else if (performance.now() - closedAt > 250) show();
  };

  onScopeDispose(stopTracking);

  return { isOpen, position, onBeforeToggle, onToggle, show, hide, toggle };
}
