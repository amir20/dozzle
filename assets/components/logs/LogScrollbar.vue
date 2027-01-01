<template>
  <!-- Stands in for the browser's scrollbar, which only knows the lines loaded so far and jumps
       with every page that comes in. This one covers the whole log, line for line, so neither
       loading nor the height of the rows moves it. Reading by keyboard goes on as before. -->
  <div
    ref="track"
    class="log-scrollbar fixed z-20 w-3 touch-none select-none pointer-coarse:pointer-events-none"
    :style="{ top: `${top}px`, left: `${right - 12}px`, height: `${height}px` }"
    aria-hidden="true"
    data-testid="log-scrollbar"
    @pointerdown="press"
    @pointermove="drag"
    @pointerup="release"
    @pointercancel="held = undefined"
  >
    <!-- Where to look: a burst of errors, and a deploy when no volume strip shows it. -->
    <span
      v-for="mark in marks"
      :key="`${mark.kind}/${mark.y}`"
      class="pointer-events-none absolute right-0.5 h-0.5 w-2 rounded-full transition-opacity duration-300"
      :class="[mark.kind === 'deploy' ? 'bg-info' : 'bg-error', { 'pointer-coarse:opacity-0': !shown }]"
      :style="{ top: `${mark.y}px` }"
      data-testid="log-scrollbar-mark"
    ></span>
    <!-- On a touch screen the thumb is there while the log moves, and has room around it for a finger. -->
    <div
      class="group/thumb pointer-coarse:before:absolute pointer-coarse:before:-inset-y-2 pointer-coarse:before:right-0 pointer-coarse:before:-left-5 pointer-coarse:before:content-['']"
      :class="[
        'absolute right-0.5 w-2 touch-none transition-opacity duration-300',
        shown ? 'pointer-coarse:pointer-events-auto' : 'pointer-coarse:opacity-0',
      ]"
      :style="{ top: `${place * (height - size)}px`, height: `${size}px` }"
      data-testid="log-scrollbar-thumb"
    >
      <div
        class="size-full rounded-full"
        :class="held ? 'bg-primary' : 'bg-base-content/30 group-hover/thumb:bg-base-content/50'"
      ></div>
      <span
        v-if="held || (moving && paused && !isMobile)"
        class="bg-base-300 text-base-content rounded-box pointer-events-none absolute top-1/2 right-full me-3 -translate-y-1/2 px-2 py-1 font-mono text-xs whitespace-nowrap shadow pointer-coarse:me-8"
        data-testid="log-scrollbar-time"
      >
        {{ held && !target ? $t("time-range.live") : clock.format(target ?? reading.from) }}
      </span>
    </div>
  </div>
</template>

<script lang="ts" setup>
import type { LogHistogram } from "@/composable/logs/logHistogram";
import { useMetricsClock, windowClock } from "@/composable/cloud/metricsTime";
import type { Deploy } from "@/composable/logs/appPage";
import { momentOf, parseAt } from "@/composable/logs/timeRange";
import { errorBursts, shareBefore, timeAtShare } from "@/composable/logs/volumeWindow";
import { showLogVolume } from "@/stores/settings";

const { volume, now, deploys, moving, top, right } = defineProps<{
  /** The lines over everything available. */
  volume: LogHistogram;
  /** What the counts go up to. */
  now: Date;
  deploys: Pick<Deploy, "at">[];
  /** The log is being scrolled. */
  moving: boolean;
  /** Where the log column starts under its header, and its right edge. */
  top: number;
  right: number;
}>();

const MIN_SIZE = 40;
// This near the end it is live.
const LIVE_PX = 6;

const { visible, paused } = useScrollContext();
const route = useRoute();
const goTo = useGoToMoment();
const clock = useMetricsClock(windowClock("7d"));
const { height: windowHeight } = useWindowSize();
const height = computed(() => Math.max(0, windowHeight.value - top - 4));

// Until its lines are in, a view opened on a moment is at that moment.
const reading = computed(() => {
  const opening = momentOf(parseAt(route.query.at) ?? { kind: "live" }) ?? now;
  return visible.value ?? { from: opening, to: opening };
});

const from = computed(() => shareBefore(volume, now, reading.value.from));
const onScreen = computed(() => shareBefore(volume, now, reading.value.to) - from.value);
const size = computed(() => Math.min(height.value, Math.max(MIN_SIZE, onScreen.value * height.value)));

// One every few pixels at most, so a dozen in a row stay marks.
const MARK_PX = 4;
const marks = computed(() => {
  const at = (kind: "deploy" | "error", moments: Date[]) =>
    [
      ...new Set(
        moments
          .filter((moment) => moment >= volume.start)
          .map((moment) => Math.floor((shareBefore(volume, now, moment) * (height.value - 2)) / MARK_PX) * MARK_PX),
      ),
    ].map((y) => ({ kind, y }));
  return [
    ...at("error", errorBursts(volume)),
    // The volume strip shows them, where there is one. Here they would bury the errors.
    ...at("deploy", showLogVolume.value && fitsVolumeStrip.value ? [] : deploys.map((deploy) => new Date(deploy.at))),
  ];
});

const held = ref<{ offset: number; place: number; moved: boolean }>();
const place = computed(() => {
  if (held.value) return held.value.place;
  if (!paused.value && visible.value) return 1;
  return onScreen.value < 1 ? Math.min(1, from.value / (1 - onScreen.value)) : 1;
});
// Without one it is the end, which is live.
const target = computed(() => {
  if (!held.value || (1 - held.value.place) * (height.value - size.value) <= LIVE_PX) return undefined;
  return timeAtShare(volume, now, held.value.place * (1 - onScreen.value));
});
const shown = computed(() => moving || !!held.value);

const track = useTemplateRef("track");
const placeAt = (e: PointerEvent, offset: number) =>
  Math.min(1, Math.max(0, (e.clientY - top - offset) / (height.value - size.value)));

function press(e: PointerEvent) {
  if (e.button !== 0 || height.value <= size.value) return;
  // Keeps the press from selecting the lines next to it.
  e.preventDefault();
  track.value!.setPointerCapture(e.pointerId);
  const inThumb = e.clientY - top - place.value * (height.value - size.value);
  // Beside the thumb it comes to the pointer.
  const onThumb = inThumb >= -8 && inThumb <= size.value + 8;
  const offset = onThumb ? inThumb : size.value / 2;
  held.value = { offset, place: placeAt(e, offset), moved: !onThumb };
}

function drag(e: PointerEvent) {
  if (!held.value) return;
  const place = placeAt(e, held.value.offset);
  held.value = { ...held.value, place, moved: held.value.moved || place !== held.value.place };
}

function release() {
  if (!held.value) return;
  if (held.value.moved) goTo(target.value);
  held.value = undefined;
}

useEventListener(window, "keydown", (e: KeyboardEvent) => e.key === "Escape" && (held.value = undefined));
</script>

<style>
html:has(.log-scrollbar) {
  scrollbar-width: none;
}
</style>
