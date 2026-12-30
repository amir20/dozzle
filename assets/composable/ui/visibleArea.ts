/** Keeps the part of the page that the on-screen keyboard leaves visible in --visible-top and
 *  --visible-height. iOS keeps laying fixed elements out under the keyboard. */
export function useVisibleArea() {
  const viewport = window.visualViewport;
  if (!viewport) return;
  const { style } = document.documentElement;
  useEventListener(viewport, ["resize", "scroll"], () => {
    // Pinch zoom shrinks the visual viewport too, and a dialog shouldn't follow that.
    const zoomed = viewport.scale > 1;
    style.setProperty("--visible-top", zoomed ? "" : `${viewport.offsetTop}px`);
    style.setProperty("--visible-height", zoomed ? "" : `${viewport.height}px`);
  });
}
