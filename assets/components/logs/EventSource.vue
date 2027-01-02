<template>
  <SearchStatus :status="searchStatus" :empty="noLogs" />
  <ul class="flex animate-pulse flex-col gap-4 p-4" v-if="loading || (noLogs && waitingForMoreLog && !inSearch)">
    <div class="flex flex-row gap-2" v-for="size in sizes">
      <div class="bg-base-content/50 h-3 w-40 shrink-0 rounded-full opacity-50"></div>
      <div class="bg-base-content/50 h-3 rounded-full opacity-50" :class="size"></div>
    </div>
    <span class="sr-only">Loading...</span>
  </ul>
  <!-- A time range with nothing in it says where the log does have lines, rather
       than the stream's "no logs yet", which reads as if the container never wrote any. -->
  <RangeEmptyState
    v-else-if="emptyRange && (emptyRange.kind === 'range' || !waitingForMoreLog) && !inSearch"
    :container="firstContainer"
    :range="emptyRange"
  />
  <EmptyState
    v-else-if="showsEmpty"
    data-testid="no-logs"
    :title="$t('label.no-logs')"
    :hint="$t('label.no-logs-hint')"
  >
    <template #icon><mdi:text-box-outline class="size-6" /></template>
  </EmptyState>
  <slot v-else :messages="messages"></slot>
  <!-- With no line yet the row that reads older ones is still there, under the notice. -->
  <slot v-if="showsEmpty && messages.length" :messages="messages"></slot>
  <IndeterminateBar :color :intensity="streaming ? 1 : 0" v-if="!historical && caughtUp && !stopped" />
</template>

<script lang="ts" setup generic="T">
import { appPageKey } from "@/composable/logs/appPage";
import { LogStreamSource } from "@/composable/logs/eventStreams";
import { HistoricalContainer, isStopped } from "@/models/Container";
import { LoadMoreLogEntry } from "@/models/LogEntry";
import { momentOf } from "@/composable/logs/timeRange";
import { isStreamLog } from "@/composable/cloud/alertMerger";
const route = useRoute();

const { entity, streamSource } = defineProps<{
  streamSource: (t: Ref<T>) => LogStreamSource;
  entity: T;
}>();

const { historical, timeRange, containers, caughtUp } = useLoggingContext();

const { messages, opened, loading, error, searchStatus } = streamSource(toRef(() => entity));

// shortcut: of several copies only the first is asked where its nearest lines are, ask them all if that is missed.
const firstContainer = computed(() => containers.value[0]);
// Edge rows are not lines: a range holding only its two edges is empty.
const failed = computed(() => messages.value.some((m) => m instanceof LoadMoreLogEntry && m.past === "failed"));
const emptyRange = computed(() => {
  const range = timeRange.value;
  if (range.kind === "live" || failed.value || loading.value || messages.value.some(isStreamLog)) return undefined;
  return range;
});

// While a search is running (or just finished), SearchStatus owns the empty
// messaging, so suppress the generic "no logs" state to avoid the false signal.
const inSearch = computed(() => searchStatus.value.active || searchStatus.value.done);

const color = computed(() => {
  if (error.value) return "error";
  if (loading.value) return "secondary";
  if (opened.value) return "primary";
  return "error";
});

// Once everything in the view has stopped there is nothing more to send, and the
// bar would only imply a stream that is not there.
const stopped = computed(() => containers.value.length > 0 && containers.value.every(isStopped));

// The bar reflects real throughput. `messages` is a shallow ref replaced once
// per buffer flush, so every arriving batch relights it and it fades back after
// a couple of seconds of quiet instead of implying logs are still pouring in.
const streaming = refAutoReset(false, 2000);
watch(messages, () => (streaming.value = true));

// A read that failed says nothing about whether there are lines.
const noLogs = computed(() => !failed.value && messages.value.every((m) => m instanceof LoadMoreLogEntry));
const waitingForMoreLog = refAutoReset(false, 3000);
watchImmediate(loading, () => (waitingForMoreLog.value = true));
const showsEmpty = computed(
  () => !loading.value && !emptyRange.value && noLogs.value && !waitingForMoreLog.value && !inSearch.value,
);

defineExpose({
  // Reading the past, the row at the bottom is what loads the lines still to come.
  clear: () => (messages.value = caughtUp.value ? [] : messages.value.slice(-1)),
});

// A historical view, or an app's page with ?at=, opens on a moment, and the reader has to land on that
// moment. `?logId` names the exact line when the thing that sent them here had
// one. A metric or container alert has no line at all, and without the second
// branch the view stayed wherever it loaded — the bottom of a window that can
// run to hundreds of lines, with the moment clicked thousands of pixels above
// the fold. That is what "show me the logs around it" showing no alert was.
const openedAt = entity instanceof HistoricalContainer ? entity.date : momentOf(timeRange.value);
// Its first line goes in the middle. Lines written at once are one row, which can be taller than the screen.
function showRow(row: HTMLElement) {
  const view = row.closest("[data-scrolling]")?.clientHeight ?? window.innerHeight;
  row.style.scrollMarginTop = `${view / 2}px`;
  row.scrollIntoView({ behavior: "instant", block: "start" });
  row.style.scrollMarginTop = "";
}
// Rows off screen have an estimated height until they are drawn. Wrapped ones then push the row down.
const page = inject(appPageKey, undefined);
if (page) page.landed.value = undefined;
function land(row: HTMLElement) {
  if (page) page.landed.value = Number(row.dataset.time) || undefined;
  showRow(row);
  requestAnimationFrame(() => requestAnimationFrame(() => row.isConnected && showRow(row)));
}
if (openedAt) {
  const targetId = typeof route.query.logId === "string" ? route.query.logId : undefined;
  let landed = false;
  watch(messages, async () => {
    // Emptied while still in the past, as for another filter: the lines come back around the moment.
    if (noLogs.value) {
      landed &&= caughtUp.value;
      return;
    }
    if (landed) return;
    landed = true;
    await nextTick();
    const byId = targetId ? document.getElementById(targetId) : null;
    if (byId) {
      land(byId);
      return;
    }
    const openedOn = openedAt.getTime();
    // The first real row at or past the moment, which is where an alert with no
    // line of its own is spliced in. Load-more rows carry `now` as their date
    // and pin to the ends, so they would match ahead of anything real.
    const isLine = (m: (typeof messages.value)[number]) => !(m instanceof LoadMoreLogEntry);
    let index = messages.value.findIndex((m) => isLine(m) && m.date.getTime() >= openedOn);
    // A filter can hide every line after it: the last one before is the closest there is.
    if (index === -1) index = messages.value.findLastIndex(isLine);
    // With folding on, that line may sit inside a collapsed run, which draws only
    // its newest line; the first line from here on that has a row is that run.
    const row = messages.value
      .slice(index)
      .map((m) => document.getElementById(m.id.toString()))
      .find((el) => el !== null);
    if (row) land(row);
    // As a linked line does: without it nothing on screen says which one is that time.
    row?.animate?.({ backgroundColor: ["var(--color-secondary)", "transparent"] }, 1400);
  });
}

const sizes = ref<string[]>([]);
watch(
  opened,
  (value) => {
    if (value) return;
    const sizeOptions = [
      "w-2/12",
      "w-3/12",
      "w-4/12",
      "w-5/12",
      "w-6/12",
      "w-7/12",
      "w-8/12",
      "w-9/12",
      "w-10/12",
      "w-11/12",
      "w-full",
    ];
    sizes.value = Array.from({ length: 18 }, () => sizeOptions[Math.floor(Math.random() * sizeOptions.length)]);
  },
  {
    flush: "sync",
    immediate: true,
  },
);
</script>
