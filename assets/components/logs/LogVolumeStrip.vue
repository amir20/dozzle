<template>
  <!-- How much the app logged around what is on screen: the time up to now, or around the
       lines being read. An hour, longer where little is logged. -->
  <div
    v-if="!unsupported"
    dir="ltr"
    class="text-base-content/50 mx-2 mt-1.5 flex items-end gap-2 font-mono text-[10px] leading-none tabular-nums md:mx-4"
    data-testid="volume-strip"
  >
    <span>{{ edge(drawn.from) }}</span>
    <LogVolumeChart class="min-w-0 flex-1" height-class="h-5" thin :data="volume" :selection="reading" :marks />
    <span>{{ edge(drawn.to) }}</span>
  </div>
</template>

<script lang="ts" setup>
import type { App } from "@/models/appKey";
import type { RemovedContainer } from "@/types/generated/container";
import { isStopped } from "@/models/Container";
import { replacedAt } from "@/composable/logs/replacedContainers";
import { knownPart, volumeWindow, withStored } from "@/composable/logs/volumeWindow";

const { app, past, moment } = defineProps<{ app: App; past: RemovedContainer[]; moment?: Date }>();

const { visible, paused, stored, replaced } = useScrollContext();
const { t } = useI18n();

const now = ref(new Date());
useIntervalFn(() => document.hidden || (now.value = new Date()), 15_000);

const range = shallowRef(volumeWindow(now.value, moment));
watch([now, visible, paused, () => moment?.getTime()], ([, , , at], [, , , before]) => {
  const next =
    at !== before
      ? volumeWindow(now.value, moment)
      : volumeWindow(now.value, moment, { shown: range.value, visible: visible.value, live: !paused.value });
  if (+next.from !== +range.value.from || +next.to !== +range.value.to) range.value = next;
});

// Lines of a container that is gone are not here to count. The ones Dozzle Cloud sent as the
// reader scrolled are; before those the answer is unknown, and the strip starts after it.
// shortcut: with a level filter on, only the stored lines it shows are counted.
const known = computed(() =>
  past.length || stored.value.length
    ? Math.min(...app.all.map((c) => c.created.getTime()), stored.value[0]?.at ?? Infinity)
    : undefined,
);
const counting = computed(() => (known.value === undefined ? range.value : knownPart(range.value, known.value)));

// Swarm and Kubernetes keep a pile of old tasks; the ones that ended before the window have nothing in it.
const counted = computed(() => {
  const { from, to } = counting.value;
  const there = app.all.filter(
    (c) => c.created <= to && !(isStopped(c) && c.finishedAt.getFullYear() > 1 && c.finishedAt < from),
  );
  // With nobody there the count still has to say so.
  return there.length ? there : app.all.slice(0, 1);
});
const { data: counts, unsupported } = useLogHistogram(counted, counting, 120);

const volume = computed(() =>
  counts.value && known.value !== undefined ? withStored(counts.value, stored.value, known.value) : counts.value,
);

// The edges name what the bars show, so while the next counts load they do not run ahead of them.
const drawn = computed(() => {
  if (!volume.value) return counting.value;
  const { start, width, total } = volume.value;
  return { from: start, to: new Date(Math.min(start.getTime() + total.length * width, now.value.getTime())) };
});

// Following the log, new lines are ahead of the last count: they sit at its end until the next one.
const reading = computed(() => {
  const { to } = drawn.value;
  return !paused.value && visible.value && visible.value.from > to ? { from: to, to } : visible.value;
});

// The rows in the log reach further back than the containers still here, and may not be loaded for those.
const marks = computed(() => {
  const there = replacedAt(app, past);
  const rows = replaced.value.filter((row) => !there.some((mark) => Math.abs(mark.at - row.at) < 60_000));
  return [...rows, ...there].map(({ at, from, to }) => ({
    at,
    title: `${from && to && from !== to ? `${t("update-marker.updated")} · ${from} → ${to}` : t("update-marker.replaced")} · ${edge(new Date(at))}`,
  }));
});

const format = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" });
const formatWithDay = new Intl.DateTimeFormat(undefined, {
  month: "short",
  day: "numeric",
  hour: "2-digit",
  minute: "2-digit",
});
const edge = (date: Date) => (date.toDateString() === now.value.toDateString() ? format : formatWithDay).format(date);
</script>
