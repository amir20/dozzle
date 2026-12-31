<template>
  <!-- How much the app logged, from its oldest line on, with a mark where a new container took
       over. It stays the same while reading; only the outline of what is on screen moves. -->
  <div
    v-if="volume || !(unsupported || failed)"
    dir="ltr"
    class="text-base-content/50 mx-2 mt-1.5 flex items-end gap-2 font-mono text-[10px] leading-none tabular-nums md:mx-4"
    data-testid="volume-strip"
  >
    <span v-if="drawn">{{ edge(drawn.from) }}</span>
    <LogVolumeChart class="min-w-0 flex-1" height-class="h-5" thin :data="volume" :selection="reading" :marks />
    <span v-if="drawn">{{ edge(drawn.to) }}</span>
  </div>
</template>

<script lang="ts" setup>
import type { App } from "@/models/appKey";
import { useCloudSearchHandoff } from "@/composable/cloud/cloudLogSearch";
import { useMetricsClock, windowClock } from "@/composable/cloud/metricsTime";
import { fetchStoredVolume, type StoredVolume } from "@/composable/cloud/storedVolume";
import { usePastContainers } from "@/composable/containers/pastContainers";
import { deployMarks } from "@/composable/logs/replacedContainers";
import { fillsTooLittle, fromFirstLine, stripStart } from "@/composable/logs/volumeWindow";

const { app } = defineProps<{ app: App }>();

const { visible } = useScrollContext();
const { t } = useI18n();

const BARS = 120;
const now = ref(new Date());

// Dozzle Cloud has the lines of the containers that are gone too, so where there are any it
// counts for all of them. Without it, or while it cannot answer, the ones still here are counted.
const { available } = useCloudSearchHandoff();
const { past, load } = usePastContainers(toRef(() => app));
const stored = shallowRef<StoredVolume>();
const asking = ref(available.value);
const ids = computed(() => app.all.map((c) => c.id));
const created = computed(() => Math.min(...app.all.map((c) => c.created.getTime())));
watch(
  [available, () => ids.value.join(), now],
  async (_, __, onCleanup) => {
    let stale = false;
    onCleanup(() => (stale = true));
    let answer: StoredVolume | undefined;
    if (available.value) {
      asking.value = !stored.value;
      try {
        await load();
        if (past.value.length) answer = await fetchStoredVolume([...ids.value, ...past.value.map((r) => r.id)]);
        // Linked after these containers started, it has less than is still here.
        if (answer && answer.counts.start.getTime() > created.value + answer.counts.width) answer = undefined;
      } catch (e) {
        console.warn(e);
        // One missed refresh is no reason to draw another strip.
        answer = stored.value;
      }
    }
    if (stale) return;
    stored.value = answer;
    asking.value = false;
  },
  { immediate: true },
);

// Nothing maps a time to a line, so where the lines start is not known up front: a container
// can be months old and keep a day of them. The first count covers its whole life, and when
// the lines fill only the end of that, a second one starts at them.
const oldest = ref(created.value);
watch(created, (at) => (oldest.value = at));

const range = computed(() => ({ from: new Date(stripStart(oldest.value, now.value.getTime())), to: now.value }));
const {
  data: counts,
  unsupported,
  failed,
} = useLogHistogram(
  computed(() => app.all),
  computed(() => (asking.value || stored.value ? undefined : range.value)),
  BARS,
);

const trimmed = computed(() => counts.value && fromFirstLine(counts.value));
const tooFew = computed(() => !!trimmed.value && fillsTooLittle(trimmed.value, counts.value!));
watch(trimmed, (lines) => lines && tooFew.value && (oldest.value = lines.start.getTime()));

// Until the second count is in: the first one would flash by.
const volume = computed(() => stored.value?.counts ?? (tooFew.value ? undefined : trimmed.value));

// A new bar when there is one to add, and the last one kept up to date. Nothing else moves.
const REFRESH_MS = 5 * 60_000;
useIntervalFn(() => {
  const at = new Date();
  const width = volume.value?.width ?? REFRESH_MS;
  // Cloud is asked again only for a whole new bar. A count that stopped short starts over every time.
  const due = stored.value
    ? Math.max(width, REFRESH_MS)
    : counts.value?.scannedFrom
      ? REFRESH_MS
      : Math.min(width, REFRESH_MS);
  if (!document.hidden && at.getTime() - now.value.getTime() >= due) now.value = at;
}, 15_000);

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
  return { from: inside(visible.value?.from ?? to), to: inside(visible.value?.to ?? to) };
});

// One mark a bar, naming every deploy in it: a dozen in an evening would hide the bars.
const marks = computed(() => {
  if (!volume.value) return [];
  const { start, width } = volume.value;
  const perBar = Object.groupBy(deployMarks(app, past.value, stored.value?.starts), ({ at }) =>
    Math.floor((at - start.getTime()) / width),
  );
  return Object.values(perBar).map((deploys) => ({
    at: deploys![0].at,
    title: deploys!
      .map(({ at, from, to }) => {
        const what =
          from && to && from !== to ? `${t("update-marker.updated")} · ${from} → ${to}` : t("update-marker.replaced");
        return `${what} · ${edge(new Date(at))}`;
      })
      .join("\n"),
  }));
});

const clock = useMetricsClock(windowClock("1h"));
const clockWithDay = useMetricsClock(windowClock("7d"));
const edge = (date: Date) =>
  (date.toDateString() === now.value.toDateString() ? clock : clockWithDay).value.format(date);
</script>
