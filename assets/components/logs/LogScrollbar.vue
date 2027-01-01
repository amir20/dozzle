<template>
  <!-- The scrollbar of the lines on the page, drawn under the header and with its errors marked.
       The volume strip has the whole log; this one is for the lines already here. Reading by
       keyboard goes on as before. -->
  <div
    v-show="scrolls"
    ref="track"
    class="log-scrollbar fixed z-20 w-3 touch-none select-none pointer-coarse:pointer-events-none"
    :style="{ top: `${top}px`, left: `${right - 12}px`, height: `${height}px` }"
    aria-hidden="true"
    data-testid="log-scrollbar"
    @pointerdown="press"
    @pointermove="drag"
    @pointerup="held = undefined"
    @pointercancel="held = undefined"
  >
    <span
      v-for="y in errors"
      :key="y"
      class="bg-error pointer-events-none absolute right-0.5 h-0.5 w-2 rounded-full transition-opacity duration-300"
      :class="{ 'pointer-coarse:opacity-0': !shown }"
      :style="{ top: `${y}px` }"
      data-testid="log-scrollbar-mark"
    ></span>
    <!-- On a touch screen the thumb is there while the log moves, and has room around it for a finger. -->
    <div
      class="group/thumb absolute right-0.5 w-2 touch-none duration-300 ease-out motion-reduce:transition-none pointer-coarse:before:absolute pointer-coarse:before:-inset-y-2 pointer-coarse:before:right-0 pointer-coarse:before:-left-5 pointer-coarse:before:content-['']"
      :class="[
        // Lines that come in change its size and place at once.
        grew && !held ? 'transition-[opacity,top,height]' : 'transition-opacity',
        shown ? 'pointer-coarse:pointer-events-auto' : 'pointer-coarse:opacity-0',
      ]"
      :style="{ top: `${place * (height - size)}px`, height: `${size}px` }"
      data-testid="log-scrollbar-thumb"
    >
      <div
        class="size-full rounded-full transition-colors duration-150"
        :class="held ? 'bg-primary' : 'bg-base-content/30 group-hover/thumb:bg-base-content/50'"
      ></div>
      <span
        v-if="visible && (held || (moving && !live && !isMobile))"
        class="bg-base-300 text-base-content rounded-box pointer-events-none absolute top-1/2 right-full me-3 -translate-y-1/2 px-2 py-1 font-mono text-xs whitespace-nowrap shadow pointer-coarse:me-8"
        data-testid="log-scrollbar-time"
      >
        {{ live ? $t("time-range.live") : clock.format(visible.from) }}
      </span>
    </div>
  </div>
</template>

<script lang="ts" setup>
import { useMetricsClock, windowClock } from "@/composable/cloud/metricsTime";

const { content, moving, top, right } = defineProps<{
  /** What holds the lines. The page scrolls it. */
  content?: HTMLElement;
  /** The log is being scrolled. */
  moving: boolean;
  /** Where the log column starts under its header, and its right edge. */
  top: number;
  right: number;
}>();

const MIN_SIZE = 40;

const { visible, paused } = useScrollContext();
const { historical } = useLoggingContext();
const live = computed(() => !paused.value && !historical.value);
const clock = useMetricsClock(windowClock("7d"));
const { height: windowHeight } = useWindowSize();
const height = computed(() => Math.max(0, windowHeight.value - top - 4));

const { y } = useWindowScroll();
const pageHeight = ref(0);
const grew = refAutoReset(false, 300);
const scrolls = computed(() => pageHeight.value > windowHeight.value + 1);
const size = computed(() =>
  Math.min(height.value, Math.max(MIN_SIZE, (windowHeight.value / Math.max(1, pageHeight.value)) * height.value)),
);

// One every few pixels at most, so a dozen in a row stay marks.
const MARK_PX = 4;
const errors = ref<number[]>([]);
function markErrors() {
  const rows = content?.querySelectorAll("li[data-log-level=error], li[data-log-level=fatal]") ?? [];
  const places = Array.from(rows, (row) => {
    const at = (row.getBoundingClientRect().top + window.scrollY) / pageHeight.value;
    return Math.floor((at * (height.value - 2)) / MARK_PX) * MARK_PX;
  });
  errors.value = [...new Set(places)];
}
const markSoon = useThrottleFn(markErrors, 250, true);

function measure() {
  const before = pageHeight.value;
  pageHeight.value = document.documentElement.scrollHeight;
  if (before && before !== pageHeight.value) grew.value = true;
  markSoon();
}
useResizeObserver(
  computed(() => content),
  measure,
);
// A full window drops a line for each that comes in, and stays as tall.
useMutationObserver(
  computed(() => content),
  markSoon,
  { childList: true, subtree: true },
);
watch([windowHeight, () => top], measure, { flush: "post" });

const held = ref<{ offset: number; place: number }>();
const place = computed(() => {
  if (held.value) return held.value.place;
  return Math.min(1, Math.max(0, y.value / Math.max(1, pageHeight.value - windowHeight.value)));
});
const shown = computed(() => moving || !!held.value);

const track = useTemplateRef("track");
function moveTo(e: PointerEvent, offset: number) {
  const place = Math.min(1, Math.max(0, (e.clientY - top - offset) / (height.value - size.value)));
  held.value = { offset, place };
  window.scrollTo({ top: place * (pageHeight.value - windowHeight.value), behavior: "instant" });
}

function press(e: PointerEvent) {
  if (e.button !== 0 || height.value <= size.value) return;
  // Keeps the press from selecting the lines next to it.
  e.preventDefault();
  track.value!.setPointerCapture(e.pointerId);
  const inThumb = e.clientY - top - place.value * (height.value - size.value);
  // Beside the thumb it comes to the pointer.
  if (inThumb >= -8 && inThumb <= size.value + 8) held.value = { offset: inThumb, place: place.value };
  else moveTo(e, size.value / 2);
}

const drag = (e: PointerEvent) => held.value && moveTo(e, held.value.offset);
</script>

<style>
html:has(.log-scrollbar) {
  scrollbar-width: none;
}
</style>
