<template>
  <!-- How much the app logged, from its oldest line on, with a mark where a new container took
       over. It stays the same while reading; only the outline of what is on screen moves. Where
       weeks of it would leave a day a few pixels, it shows one week and turns to the others. -->
  <div
    v-if="!hidden"
    ref="strip"
    dir="ltr"
    class="text-base-content/50 mx-2 mt-2 font-mono text-[10px] leading-none tabular-nums select-none md:mx-4"
    data-testid="volume-strip"
  >
    <div class="flex items-start gap-1">
      <button
        v-if="paged"
        type="button"
        class="turn"
        :aria-label="$t('time-range.show-earlier')"
        :disabled="shown!.from <= axis!.from"
        data-testid="volume-earlier"
        @click="showTo(shown!.to - WEEK)"
      >
        <mdi:chevron-left />
      </button>
      <mdi:cloud-outline v-else-if="starts" class="text-info me-1 mt-2 size-3.5 shrink-0" :title="$t('cloud.title')" />
      <!-- Press for the lines of that time, or drag to see it first. -->
      <div
        ref="track"
        class="relative -my-2 min-w-0 flex-1 touch-none py-2"
        :class="{ 'cursor-pointer': drawn }"
        data-testid="volume-track"
        @pointerdown="press"
        @pointermove="track!.hasPointerCapture($event.pointerId) && (picked = timeAt($event))"
        @pointerup="release"
        @pointercancel="picked = undefined"
      >
        <!-- All of it is drawn, and slides under this window of a week. Where nothing lies beyond it,
             there is room for the half of a mark that sticks out. -->
        <div
          class="-my-2 overflow-hidden py-2"
          :class="{ '-ms-1 ps-1': shown?.from === axis?.from, '-me-1 pe-1': shown?.to === axis?.to }"
          data-testid="volume-window"
        >
          <div
            class="transition-transform duration-300 ease-out motion-reduce:transition-none"
            :style="slide"
            data-testid="volume-slide"
          >
            <LogVolumeChart height-class="h-7" thin :data="bars" :selection="reading" :marks />
            <div class="relative mt-1.5 h-3">
              <span
                v-for="label in labels"
                :key="label.at"
                class="absolute whitespace-nowrap transition-opacity duration-200"
                :class="[label.align, { 'opacity-0': !label.fits }]"
                :style="{ left: label.left }"
                :data-testid="label.testid"
                >{{ label.text }}</span
              >
            </div>
          </div>
        </div>
        <Transition name="pick">
          <div v-if="picked" class="pointer-events-none absolute inset-0 z-10">
            <span
              class="bg-primary absolute top-1 h-8 w-0.5 -translate-x-1/2 rounded-full"
              :style="{ left: picked.left }"
            ></span>
            <!-- Above a finger, which would hide it below. -->
            <span
              class="bg-base-300 text-base-content rounded-box absolute top-full -translate-x-1/2 px-2.5 py-1.5 text-xs whitespace-nowrap shadow-md pointer-coarse:top-auto pointer-coarse:bottom-full"
              :style="{ left: `clamp(4rem, ${picked.left}, 100% - 4rem)` }"
              data-testid="volume-picked"
            >
              {{ picked.at ? clockWithDay.format(picked.at) : $t("time-range.live") }}
            </span>
          </div>
        </Transition>
      </div>
      <button
        v-if="paged"
        type="button"
        class="turn"
        :aria-label="$t('time-range.show-later')"
        :disabled="shown!.to >= axis!.to"
        data-testid="volume-later"
        @click="showTo(shown!.to + WEEK)"
      >
        <mdi:chevron-right />
      </button>
    </div>
    <!-- Everything there is, and where in it this week lies. -->
    <div v-if="paged" class="flex items-center gap-1" aria-hidden="true">
      <span class="flex w-8 shrink-0 justify-center">
        <mdi:cloud-outline v-if="starts" class="text-info size-3.5" :title="$t('cloud.title')" />
      </span>
      <div
        ref="rail"
        class="group/rail relative h-4 flex-1 cursor-pointer touch-none pointer-coarse:h-5"
        data-testid="volume-rail"
        @pointerdown="pressRail"
        @pointermove="rail!.hasPointerCapture($event.pointerId) && slideRail($event)"
      >
        <span class="bg-base-content/10 absolute inset-x-0 top-1/2 h-1 -translate-y-1/2 rounded-full"></span>
        <span
          class="bg-base-content/40 group-hover/rail:bg-base-content/60 group-active/rail:bg-primary absolute top-1/2 h-1 -translate-y-1/2 rounded-full transition-[left,background-color] duration-300 ease-out motion-reduce:transition-none"
          :style="{ left: percent(shown!.from), width: `${(WEEK / (axis!.to - axis!.from)) * 100}%` }"
        ></span>
      </div>
      <span class="w-8 shrink-0"></span>
    </div>
  </div>
</template>

<script lang="ts" setup>
import { useMetricsClock, windowClock } from "@/composable/cloud/metricsTime";
import { appPageKey } from "@/composable/logs/appPage";
import { parseAt, momentOf } from "@/composable/logs/timeRange";
import { axisTimes, DAY, widerBars } from "@/composable/logs/volumeWindow";

const { volume, hidden, now, starts, deploys, weekTo } = inject(appPageKey)!;
const { visible, paused } = useScrollContext();
const route = useRoute();
const goTo = useGoToMoment();
const { t } = useI18n();

const WEEK = 7 * DAY;
// Narrower than this, a month leaves under 30px for a day: an hour is a pixel.
const FITS_ALL_PX = 900;
// A bar and the gap after it.
const BAR_PX = 3.6;

const strip = useTemplateRef("strip");
const track = useTemplateRef("track");
const rail = useTemplateRef("rail");
const { width: stripWidth } = useElementSize(strip);
const { width: trackWidth } = useElementSize(track);

const drawn = computed(() => {
  if (!volume.value) return undefined;
  const { start, width, total } = volume.value;
  return { from: start, to: new Date(Math.min(start.getTime() + total.length * width, now.value.getTime())) };
});

// A day more than a week is not worth turning a page for, nor a week a few bars wide: Docker can keep years.
const paged = computed(
  () =>
    !!drawn.value &&
    stripWidth.value > 0 &&
    stripWidth.value < FITS_ALL_PX &&
    volume.value!.width <= DAY / 4 &&
    drawn.value.to.getTime() - drawn.value.from.getTime() > WEEK + DAY,
);

const bars = computed(() => {
  const h = volume.value;
  if (!h || !trackWidth.value) return h;
  const px = (trackWidth.value * h.width) / (paged.value ? WEEK : h.total.length * h.width);
  return widerBars(h, Math.ceil(BAR_PX / px));
});
/** All the time the bars stand for. The last one can end a little after now. */
const axis = computed(() => {
  if (!bars.value) return undefined;
  const from = bars.value.start.getTime();
  return { from, to: from + bars.value.total.length * bars.value.width };
});
/** The part of it on screen. */
const shown = computed(() => {
  if (!axis.value || !paged.value) return axis.value;
  const to = Math.min(axis.value.to, Math.max(axis.value.from + WEEK, weekTo.value ?? Infinity));
  return { from: to - WEEK, to };
});
const showTo = (at: number) => (weekTo.value = at >= axis.value!.to ? undefined : at);

const share = (at: number) => (at - axis.value!.from) / (axis.value!.to - axis.value!.from);
const percent = (at: number) => `${share(at) * 100}%`;
const slide = computed(() => {
  if (!paged.value) return undefined;
  const scale = (axis.value!.to - axis.value!.from) / WEEK;
  return { width: `${scale * 100}%`, transform: `translateX(-${percent(shown.value!.from)})` };
});

// Lines newer than the last bar sit at the end, and ones from before the first at the start.
const reading = computed(() => {
  if (!drawn.value) return undefined;
  const { from, to } = drawn.value;
  const inside = (at: Date) => (at < from ? from : at > to ? to : at);
  // Until its lines are in, a view opened on a moment is at that moment.
  const opening = momentOf(parseAt(route.query.at) ?? { kind: "live" }) ?? to;
  return { from: inside(visible.value?.from ?? opening), to: inside(visible.value?.to ?? opening) };
});

// Reading on into another week turns to it, and going live to the newest. New lines turn nothing:
// while the log is followed, the reader can look through the weeks.
const live = computed(() => !paused.value && !route.query.at);
watch(live, (live) => live && (weekTo.value = undefined), { immediate: true });
watch(
  [() => visible.value?.from.getTime(), paged],
  () => {
    if (live.value || !paged.value || !reading.value) return;
    const { from, to } = shown.value!;
    const at = reading.value.from.getTime();
    if (reading.value.to.getTime() >= from && at <= to) return;
    showTo(axis.value!.to - Math.floor((axis.value!.to - at) / WEEK) * WEEK);
  },
  { immediate: true },
);

// One mark a bar, naming every deploy in it: a dozen in an evening would hide the bars.
const marks = computed(() => {
  if (!bars.value) return [];
  const { start, width } = bars.value;
  const perBar = Object.groupBy(deploys.value, ({ at }) => Math.floor((at - start.getTime()) / width));
  return Object.values(perBar).map((deploys) => ({
    at: deploys![0].at,
    title: deploys!
      .map(({ at, from, to, name }) => {
        const what =
          from && to && from !== to ? `${t("update-marker.updated")} · ${from} → ${to}` : t("update-marker.replaced");
        return `${name ? `${name} · ` : ""}${what} · ${edge(new Date(at))}`;
      })
      .join("\n"),
  }));
});

const clock = useMetricsClock(windowClock("1h"));
const clockWithDay = useMetricsClock(windowClock("7d"));
const dayOfMonth = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric" });
const edge = (date: Date) =>
  (date.toDateString() === now.value.toDateString() ? clock : clockWithDay).value.format(date);

const LABEL_PX = { time: 72, day: 48, start: 136, end: 52 };
const labels = computed(() => {
  if (!axis.value || !shown.value || !trackWidth.value) return [];
  const { from, to } = axis.value;
  const msPerPx = (shown.value.to - shown.value.from) / trackWidth.value;
  const days = shown.value.to - shown.value.from > 2 * DAY;
  const half = (LABEL_PX.day / 2) * msPerPx;
  const inView = (at: number) => at >= shown.value!.from + half && at <= shown.value!.to - half;
  const start = (days ? LABEL_PX.day * 1.5 : LABEL_PX.start) * msPerPx;
  const times = axisTimes(from, to, days ? Math.max(LABEL_PX.day * msPerPx, DAY) : LABEL_PX.time * msPerPx).filter(
    ({ at }) => at >= from + start && at <= to - LABEL_PX.end * msPerPx,
  );
  return [
    {
      at: from,
      left: "0%",
      text: (days ? dayOfMonth : clockWithDay.value).format(drawn.value!.from),
      align: "",
      fits: true,
      testid: "volume-start",
    },
    ...times.map(({ at, day }) => ({
      at,
      left: percent(at),
      // A clock time right after midnight would not say of which day.
      text: (day || new Date(at).getHours() + new Date(at).getMinutes() === 0 ? dayOfMonth : clock.value).format(at),
      align: "-translate-x-1/2",
      fits: !paged.value || inView(at),
      testid: undefined,
    })),
    { at: to, left: "100%", text: t("time-range.live"), align: "-translate-x-full", fits: true, testid: undefined },
  ];
});

// Without `at` it is the end, which is live.
const picked = ref<{ left: string; at?: Date }>();
// How near a mark or the end counts as on it.
const SNAP_PX = 6;
// Let go this far above or below it and nothing happens, as with any slider.
const CANCEL_PX = 80;

function timeAt(e: PointerEvent) {
  const { from, to } = shown.value!;
  const box = track.value!.getBoundingClientRect();
  if (e.clientY < box.top - CANCEL_PX || e.clientY > box.bottom + CANCEL_PX) return undefined;
  const x = Math.min(box.width, Math.max(0, e.clientX - box.left));
  const place = (at: number) => ((at - from) / (to - from)) * box.width;
  const end = place(drawn.value!.to.getTime());
  if (x >= end - SNAP_PX) return { left: `${(end / box.width) * 100}%` };
  const mark = marks.value
    .filter(({ at }) => Math.abs(place(at) - x) <= SNAP_PX)
    .sort((a, b) => Math.abs(place(a.at) - x) - Math.abs(place(b.at) - x))[0];
  const at = mark?.at ?? from + (x / box.width) * (to - from);
  return { left: `${(place(at) / box.width) * 100}%`, at: new Date(at) };
}

function press(e: PointerEvent) {
  if (!drawn.value || e.button !== 0) return;
  track.value!.setPointerCapture(e.pointerId);
  picked.value = timeAt(e);
}

function release() {
  if (!picked.value) return;
  goTo(picked.value.at);
  picked.value = undefined;
}

function pressRail(e: PointerEvent) {
  if (e.button !== 0) return;
  rail.value!.setPointerCapture(e.pointerId);
  slideRail(e);
}

// The week comes to the pointer, a day at a time.
function slideRail(e: PointerEvent) {
  const box = rail.value!.getBoundingClientRect();
  const { from, to } = axis.value!;
  const middle = from + ((e.clientX - box.left) / box.width) * (to - from);
  showTo(Math.max(from + WEEK, to - Math.round((to - middle - WEEK / 2) / DAY) * DAY));
}
</script>

<style scoped>
@reference "@/main.css";
.turn {
  @apply text-primary relative flex h-7 w-8 shrink-0 cursor-pointer items-center justify-center rounded-md text-xl transition-[background-color,color,scale] duration-150;
  &:active {
    @apply scale-90;
  }
  /* A finger gets the height of the labels too. */
  &::after {
    content: "";
    @apply absolute inset-x-0 -inset-y-2;
  }
  &:disabled {
    @apply text-base-content/20 scale-100 cursor-default;
  }
  @media (hover: hover) {
    &:hover:enabled {
      @apply bg-base-content/10;
    }
  }
}
.pick-enter-active,
.pick-leave-active {
  @apply transition-opacity duration-150;
}
.pick-enter-from,
.pick-leave-to {
  @apply opacity-0;
}
</style>
