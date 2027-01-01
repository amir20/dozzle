<template>
  <slot></slot>
</template>

<script lang="ts" setup>
import type { App } from "@/models/appKey";
import { useCloudSearchHandoff } from "@/composable/cloud/cloudLogSearch";
import { fetchStoredVolume, MAX_COUNTED, type StoredVolume } from "@/composable/cloud/storedVolume";
import { partsOf, usePastContainers } from "@/composable/containers/pastContainers";
import { fillsTooLittle, fromFirstLine, stripStart } from "@/composable/logs/volumeWindow";
import { deployMarks } from "@/composable/logs/replacedContainers";
import { appPageKey, hiddenContainers } from "@/composable/logs/appPage";
import { showLogVolume } from "@/stores/settings";

// What outlives the log view: a jump to another moment is a new view, and neither the
// counts on the strip nor the filters picked have anything to do with it.
const { app } = defineProps<{ app: App }>();

const shown = computed(() => showLogVolume.value);

// Two hours each over a month. The strip adds them up to what fits, and a week of them is still bars.
const BARS = 400;
// Without Cloud every line on disk is read to count them, two containers at a time on each host. A
// group of more than this, or one that takes longer, has no strip.
const MAX_GROUP_READ = 25;
const MAX_GROUP_WAIT_MS = 10_000;
const tooMany = computed(() => !!app.group && app.all.length > MAX_GROUP_READ);
// As far back as Cloud keeps lines on any plan.
const CLOUD_WINDOW_MS = 30 * 24 * 60 * 60_000;
const now = ref(new Date());

// Dozzle Cloud has the lines of the containers that are gone too, and counts from an index where
// Docker reads the whole log from disk, which takes seconds on a busy container. Without it, or
// while it cannot answer, the ones still here are counted.
const { available } = useCloudSearchHandoff();
const { past, load } = usePastContainers(toRef(() => app));
const stored = shallowRef<StoredVolume>();
const asking = ref(available.value);
// Cloud was asked once, if it can be: what it did not count is not coming.
const asked = ref(!available.value);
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
        if (answer && !tooMany.value && answer.counts.start.getTime() > enough + answer.counts.width) {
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
    asked.value = true;
  },
  { immediate: true },
);

// Nothing maps a time to a line, so where the lines start is not known up front: a container
// can be months old and keep a day of them. The first count covers its whole life, and when
// the lines fill only the end of that, a second one starts at them.
const oldest = ref(created.value);
watch(created, (at) => (oldest.value = at));

// Once a group could not be counted it stays so, or the strip would come and go while reading.
const gaveUp = ref(false);
const uncounted = computed(() => gaveUp.value || tooMany.value || app.all.length === 0);
const range = computed(() => ({ from: new Date(stripStart(oldest.value, now.value.getTime())), to: now.value }));
const {
  data: counts,
  unsupported,
  failed,
} = useLogHistogram(
  computed(() => app.all),
  computed(() => (!shown.value || asking.value || stored.value || uncounted.value ? undefined : range.value)),
  BARS,
  app.group && MAX_GROUP_WAIT_MS,
);

watch(failed, (now) => now && app.group && (gaveUp.value = true));

const trimmed = computed(() => counts.value && fromFirstLine(counts.value));
const tooFew = computed(() => !!trimmed.value && fillsTooLittle(trimmed.value, counts.value!));
watch(trimmed, (lines) => lines && tooFew.value && (oldest.value = lines.start.getTime()));

// Until the second count is in: the first one would flash by.
const volume = computed(() => stored.value?.counts ?? (tooFew.value ? undefined : trimmed.value));

// What a bar on screen stands for, at the least.
const REFRESH_BARS = 3;
// A new bar when there is one to add, and the last one kept up to date. Nothing else moves.
const REFRESH_MS = 5 * 60_000;
useIntervalFn(() => {
  const at = new Date();
  const width = volume.value?.width ?? REFRESH_MS;
  // Cloud is asked again only for a whole new bar. A count that stopped short starts over every time, and a group reads many logs.
  const due = stored.value
    ? Math.max(width, REFRESH_MS)
    : app.group || counts.value?.scannedFrom
      ? REFRESH_MS
      : Math.min(width * REFRESH_BARS, REFRESH_MS);
  if (shown.value && !document.hidden && at.getTime() - now.value.getTime() >= due) now.value = at;
}, 15_000);

const hidden = computed(() => !volume.value && (unsupported.value || failed.value || (uncounted.value && asked.value)));

const starts = computed(() => stored.value?.starts);
const deploys = computed(() =>
  partsOf(app, past.value)
    .flatMap((part) =>
      deployMarks(part.app, part.past, starts.value).map((mark) => ({
        ...mark,
        name: app.group && part.app.name,
        hidden: part.app.all.every((c) => hiddenIds.value.has(c.id)),
      })),
    )
    .sort((a, b) => a.at - b.at),
);

const hiddenCopies = ref<ReadonlySet<string>>(new Set());
const hiddenIds = computed(() => hiddenContainers(app, hiddenCopies.value, past.value));

provide(appPageKey, {
  volume,
  hidden,
  weekTo: ref(),
  now,
  oldest: created,
  past,
  starts,
  deploys,
  filters: undefined,
  hiddenCopies,
  hiddenIds,
  landed: ref(),
  visit: app.group ? undefined : useLastVisit(toRef(() => app)),
});
</script>
