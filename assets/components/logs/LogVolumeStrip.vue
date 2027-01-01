<template>
  <!-- How much the app logged, from its oldest line on, with a mark where a new container took
       over. It stays the same while reading; only the outline of what is on screen moves. -->
  <div
    v-if="!hidden"
    dir="ltr"
    class="text-base-content/50 mx-2 mt-1.5 flex items-end gap-2 font-mono text-[10px] leading-none tabular-nums md:mx-4"
    data-testid="volume-strip"
  >
    <mdi:cloud-outline v-if="starts" class="text-info size-3 shrink-0" :title="$t('cloud.title')" />
    <span v-if="drawn">{{ edge(drawn.from) }}</span>
    <!-- Press for the lines of that time, or drag to see it first. Taller than the bars, for a finger. -->
    <div
      ref="track"
      class="relative -my-1.5 min-w-0 flex-1 touch-none py-1.5 select-none pointer-coarse:-mb-4 pointer-coarse:pb-4"
      :class="{ 'cursor-pointer': drawn }"
      data-testid="volume-track"
      @pointerdown="press"
      @pointermove="track!.hasPointerCapture($event.pointerId) && (picked = timeAt($event))"
      @pointerup="release"
      @pointercancel="picked = undefined"
    >
      <LogVolumeChart height-class="h-5" thin :data="volume" :selection="reading" :marks />
      <template v-if="picked">
        <span
          class="bg-primary pointer-events-none absolute top-1.5 h-5 w-0.5 -translate-x-1/2"
          :style="{ left: picked.left }"
        ></span>
        <!-- Above a finger, which would hide it below. -->
        <span
          class="bg-base-300 text-base-content rounded-box pointer-events-none absolute top-full z-10 -translate-x-1/2 px-2 py-1 text-xs whitespace-nowrap shadow pointer-coarse:top-auto pointer-coarse:bottom-full"
          :style="{ left: `clamp(4rem, ${picked.left}, 100% - 4rem)` }"
          data-testid="volume-picked"
        >
          {{ picked.at ? clockWithDay.format(picked.at) : $t("time-range.live") }}
        </span>
      </template>
    </div>
    <span v-if="drawn">{{ edge(drawn.to) }}</span>
  </div>
</template>

<script lang="ts" setup>
import type { App } from "@/models/appKey";
import { useMetricsClock, windowClock } from "@/composable/cloud/metricsTime";
import { partsOf } from "@/composable/containers/pastContainers";
import { deployMarks } from "@/composable/logs/replacedContainers";
import { appPageKey } from "@/composable/logs/appPage";
import { parseAt, momentOf } from "@/composable/logs/timeRange";

const { app } = defineProps<{ app: App }>();

const { volume, hidden, now, past, starts } = inject(appPageKey)!;
const { visible } = useScrollContext();
const route = useRoute();
const goTo = useGoToMoment();
const { t } = useI18n();

const drawn = computed(() => {
  if (!volume.value) return undefined;
  const { start, width, total } = volume.value;
  return { from: start, to: new Date(Math.min(start.getTime() + total.length * width, now.value.getTime())) };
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

// One mark a bar, naming every deploy in it: a dozen in an evening would hide the bars.
const marks = computed(() => {
  if (!volume.value) return [];
  const { start, width } = volume.value;
  const deploys = partsOf(app, past.value)
    // Among several apps a mark says whose it is.
    .flatMap((part) =>
      deployMarks(part.app, part.past, starts.value).map((mark) => ({ ...mark, name: app.group && part.app.name })),
    )
    .sort((a, b) => a.at - b.at);
  const perBar = Object.groupBy(deploys, ({ at }) => Math.floor((at - start.getTime()) / width));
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
const edge = (date: Date) =>
  (date.toDateString() === now.value.toDateString() ? clock : clockWithDay).value.format(date);

const track = useTemplateRef("track");
// Without `at` it is the end, which is live.
const picked = ref<{ left: string; at?: Date }>();
// How near a mark or the end counts as on it.
const SNAP_PX = 6;
// Let go this far above or below it and nothing happens, as with any slider.
const CANCEL_PX = 80;

function timeAt(e: PointerEvent) {
  const { start, width, total } = volume.value!;
  const box = track.value!.getBoundingClientRect();
  if (e.clientY < box.top - CANCEL_PX || e.clientY > box.bottom + CANCEL_PX) return undefined;
  const span = width * total.length;
  const x = Math.min(box.width, Math.max(0, e.clientX - box.left));
  const place = (at: number) => ((at - start.getTime()) / span) * box.width;
  const end = place(drawn.value!.to.getTime());
  if (x >= end - SNAP_PX) return { left: `${(end / box.width) * 100}%` };
  const mark = marks.value
    .filter(({ at }) => Math.abs(place(at) - x) <= SNAP_PX)
    .sort((a, b) => Math.abs(place(a.at) - x) - Math.abs(place(b.at) - x))[0];
  const at = mark?.at ?? start.getTime() + (x / box.width) * span;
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
</script>
