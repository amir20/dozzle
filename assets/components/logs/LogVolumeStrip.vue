<template>
  <!-- How much the app logged, over all the lines it still has. It stays the same while
       reading; only the outline of what is on screen moves. -->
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
import { replacementMarks } from "@/composable/logs/replacedContainers";
import { fillsTooLittle, fromFirstLine, stripStart } from "@/composable/logs/volumeWindow";

const { app, past } = defineProps<{ app: App; past: RemovedContainer[] }>();

const { visible, replaced } = useScrollContext();
const { t } = useI18n();

const BARS = 120;

// Nothing maps a time to a line, so where the lines start is not known up front: a container
// can be months old and keep a day of them. The first count covers its whole life, and when
// the lines fill only the end of that, a second one starts at them.
const created = computed(() => Math.min(...app.all.map((c) => c.created.getTime())));
const oldest = ref(created.value);
const now = ref(new Date());
watch(created, (at) => (oldest.value = at));

const range = computed(() => ({ from: new Date(stripStart(oldest.value, now.value.getTime())), to: now.value }));
const { data: counts, unsupported } = useLogHistogram(
  computed(() => app.all),
  range,
  BARS,
);

const trimmed = computed(() => counts.value && fromFirstLine(counts.value));
const tooFew = computed(() => !!trimmed.value && fillsTooLittle(trimmed.value, counts.value!));
watch(trimmed, (lines) => lines && tooFew.value && (oldest.value = lines.start.getTime()));

// Until the second count is in: the first one would flash by.
const volume = computed(() => (tooFew.value ? undefined : trimmed.value));

// A new bar when there is one to add. Over days that is once an hour, and nothing moves in between.
useIntervalFn(() => {
  const at = new Date();
  if (!document.hidden && at.getTime() - now.value.getTime() >= (counts.value?.width ?? 0)) now.value = at;
}, 15_000);

const drawn = computed(() => {
  if (!volume.value) return range.value;
  const { start, width, total } = volume.value;
  return { from: start, to: new Date(Math.min(start.getTime() + total.length * width, now.value.getTime())) };
});

// Lines newer than the last bar sit at the end, and ones Dozzle Cloud kept from before the first at the start.
const reading = computed(() => {
  if (!visible.value) return undefined;
  const { from, to } = drawn.value;
  const inside = (at: Date) => (at < from ? from : at > to ? to : at);
  return { from: inside(visible.value.from), to: inside(visible.value.to) };
});

const marks = computed(() =>
  replacementMarks(app, past, replaced.value).map(({ at, from, to }) => ({
    at,
    title: `${from && to && from !== to ? `${t("update-marker.updated")} · ${from} → ${to}` : t("update-marker.replaced")} · ${edge(new Date(at))}`,
  })),
);

const format = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" });
const formatWithDay = new Intl.DateTimeFormat(undefined, {
  month: "short",
  day: "numeric",
  hour: "2-digit",
  minute: "2-digit",
});
const edge = (date: Date) => (date.toDateString() === now.value.toDateString() ? format : formatWithDay).format(date);
</script>
