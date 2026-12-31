<template>
  <slot></slot>
</template>

<script lang="ts" setup>
import type { App } from "@/models/appKey";
import { useCloudSearchHandoff } from "@/composable/cloud/cloudLogSearch";
import { fetchStoredVolume, MAX_COUNTED, type StoredVolume } from "@/composable/cloud/storedVolume";
import { usePastContainers } from "@/composable/containers/pastContainers";
import { fillsTooLittle, fromFirstLine, stripStart } from "@/composable/logs/volumeWindow";
import { appPageKey, hiddenContainers } from "@/composable/logs/appPage";
import { showLogVolume } from "@/stores/settings";

// What outlives the log view: a jump to another moment is a new view, and neither the
// counts on the strip nor the filters picked have anything to do with it.
const { app } = defineProps<{ app: App }>();

const shown = computed(() => showLogVolume.value && fitsVolumeStrip.value);

const BARS = 120;
// As far back as Cloud counts on any plan.
const CLOUD_WINDOW_MS = 14 * 24 * 60 * 60_000;
const now = ref(new Date());

// Dozzle Cloud has the lines of the containers that are gone too, and counts from an index where
// Docker reads the whole log from disk, which takes seconds on a busy container. Without it, or
// while it cannot answer, the ones still here are counted.
const { available } = useCloudSearchHandoff();
const { past, load } = usePastContainers(toRef(() => app));
const stored = shallowRef<StoredVolume>();
const asking = ref(available.value);
const ids = computed(() => app.all.map((c) => c.id));
// Cloud leaves out what these keep from it, and copies over its own cap. Docker has them all.
const countedByCloud = computed(
  () => ids.value.length <= MAX_COUNTED && !app.all.some((c) => c.labels["dev.dozzle.cloud.min_level"]),
);
// The containers Cloud holds less of than is still here, as on a plan that keeps a day.
let tooShort = "";
const created = computed(() => Math.min(...app.all.map((c) => c.created.getTime())));
watch(
  [available, () => ids.value.join(), now, shown],
  async (_, __, onCleanup) => {
    let stale = false;
    onCleanup(() => (stale = true));
    let answer: StoredVolume | undefined;
    if (!shown.value) return;
    const key = ids.value.join();
    if (available.value && countedByCloud.value && key !== tooShort) {
      asking.value = !stored.value;
      try {
        // Most apps have nothing removed, so theirs are counted while that is being asked.
        const alone = past.value.length ? undefined : fetchStoredVolume(ids.value);
        alone?.catch(() => {});
        await load();
        answer = await (past.value.length ? fetchStoredVolume([...ids.value, ...past.value.map((r) => r.id)]) : alone);
        // Linked after these containers started, or keeping a day, it can have less than is still here.
        const enough = Math.max(created.value, now.value.getTime() - CLOUD_WINDOW_MS);
        if (answer && answer.counts.start.getTime() > enough + answer.counts.width) {
          answer = undefined;
          tooShort = key;
        }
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
  computed(() => (!shown.value || asking.value || stored.value ? undefined : range.value)),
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
  if (shown.value && !document.hidden && at.getTime() - now.value.getTime() >= due) now.value = at;
}, 15_000);

const hidden = computed(() => !volume.value && (unsupported.value || failed.value));

const hiddenCopies = ref<ReadonlySet<string>>(new Set());
const hiddenIds = computed(() => hiddenContainers(app, hiddenCopies.value, past.value));

provide(appPageKey, {
  volume,
  hidden,
  now,
  past,
  starts: computed(() => stored.value?.starts),
  filters: undefined,
  hiddenCopies,
  hiddenIds,
});
</script>
