<template>
  <ul
    ref="list"
    dir="ltr"
    class="group pt-4"
    :class="{ 'disable-wrap': !softWrap, [size]: true, compact, 'highlight-errors': highlightErrors }"
    data-logs
  >
    <template v-for="{ item, key, run, folded } in rows" :key="key">
      <li
        :id="item.id.toString()"
        :data-time="item.date.getTime()"
        :data-log-level="rowLevel(item)"
        :data-from-cloud="item.fromCloud || undefined"
        class="group/entry"
        :class="{ 'log-permalink-target': permalinkLogId === item.id.toString() }"
      >
        <component
          :is="item.getComponent()"
          :log-entry="item"
          v-bind="run ? { fold: run, onToggleFold: () => toggleRun(run.id) } : {}"
        />
      </li>
      <li
        v-if="lastFromCloud && (item === lastFromCloud || folded?.includes(lastFromCloud))"
        :data-time="item.date.getTime()"
        class="text-base-content/70 justify-center gap-2 font-sans text-xs"
        data-testid="from-cloud-edge"
      >
        <mdi:arrow-up class="size-3.5" />
        <mdi:cloud-outline class="text-info size-4" />
        {{ $t("removed-container.above-from-cloud") }}
      </li>
      <li v-if="offer && (item === offer.line || folded?.includes(offer.line))" :data-time="item.date.getTime()">
        <RepeatedErrorOffer :error="offer" :messages @hide="offerHidden = true" />
      </li>
    </template>
  </ul>
</template>

<script lang="ts" setup>
import {
  AlertLogEntry,
  CloudEventLogEntry,
  ComplexLogEntry,
  DeployLogEntry,
  SimpleLogEntry,
  LoadMoreLogEntry,
  type LogEntry,
  type LogMessage,
} from "@/models/LogEntry";
import { repeatKey, type FoldRun } from "@/utils/readable";
import { nextRepeatedError, type RepeatedError } from "@/composable/logs/repeatedError";
import { foldRepeats } from "@/stores/settings";
import { isStopped } from "@/models/Container";

const { progress, currentDate, available, visible } = useScrollContext();

const { messages, offerCloud = false } = defineProps<{
  messages: LogEntry<LogMessage>[];
  /** A real log view, not a sample in settings or an alert's preview. */
  offerCloud?: boolean;
}>();

const { containers } = useLoggingContext();

// Only real log output gets the row tint. Alert, cloud-event and update rows
// already carry their own marker and deliberately leave the row background alone,
// so tinting them would fight styling they own.
const rowLevel = (item: LogEntry<LogMessage>) =>
  item instanceof AlertLogEntry || item instanceof CloudEventLogEntry || item instanceof DeployLogEntry
    ? undefined
    : item.level;

const route = useRoute();
const permalinkLogId = computed(() => (typeof route.query.logId === "string" ? route.query.logId : ""));

// ─── Folding repeats ─────────────────────────────────────────────────────
//
// With foldRepeats on, lines in a row from the same container, at the same
// level and saying the same thing show once: the newest of them, with ×N. Only
// plain and structured output folds; alerts, deploys and the rest never do.
// The ×N opens the run to show each line, and closes it again. The row draws it
// after its own message, so only plain and structured rows are given `fold`.
type Row = {
  item: LogEntry<LogMessage>;
  key: string | number;
  run?: FoldRun;
  /** The lines a closed run stands for. */
  folded?: LogEntry<LogMessage>[];
};

const openRuns = ref(new Set<number>());
function toggleRun(id: number) {
  const next = new Set(openRuns.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  openRuns.value = next;
}

function foldKey(item: LogEntry<LogMessage>): string | undefined {
  // A permalinked line must stay on screen to be scrolled to.
  if (item.id.toString() === permalinkLogId.value) return undefined;
  let says: string | undefined;
  if (item instanceof SimpleLogEntry) says = item.message.slice(item.timestampPrefix);
  else if (item instanceof ComplexLogEntry) says = repeatKey(item.message);
  return says === undefined ? undefined : `${item.containerID}\u0000${item.level}\u0000${says}`;
}

const rows = computed<Row[]>(() => {
  if (!foldRepeats.value) return messages.map((item) => ({ item, key: item.id }));
  const runs: Array<{ key?: string; items: LogEntry<LogMessage>[] }> = [];
  for (const item of messages) {
    const key = foldKey(item);
    const last = runs.at(-1);
    if (key !== undefined && last?.key === key) last.items.push(item);
    else runs.push({ key, items: [item] });
  }
  return runs.flatMap(({ items }): Row[] => {
    const id = items[0].id;
    if (items.length === 1) return [{ item: items[0], key: id }];
    const open = openRuns.value.has(id);
    const run = { id, size: items.length, open };
    // Keyed by the run, not by its newest line, so a run that grows while you
    // read it stays the same row.
    if (!open) return [{ item: items.at(-1)!, key: `run-${id}`, run, folded: items }];
    return items.map((item, i) => ({ item, key: item.id, run: i === items.length - 1 ? run : undefined }));
  });
});

// Under it a row says so: where the lines Dozzle Cloud kept end and the ones still here begin.
const lastFromCloud = computed(() => messages.findLast((m) => m.fromCloud));

// ─── An error that keeps coming back ─────────────────────────────────────
//
// Unlinked, the error that repeats most in these lines gets one row under it that
// says so and offers an alert or the cause. Counted here: nothing is sent before linking.
const { linked, canLink } = useCloudSurface();
const { isSearching } = useSearchFilter();
const offerHidden = useStorage("DOZZLE_REPEAT_OFFER_HIDDEN", false);
const canOffer = computed(
  () => offerCloud && canLink.value && !linked.value && !offerHidden.value && !isSearching.value,
);
const offer = shallowRef<RepeatedError>();
watchEffect(() => (offer.value = canOffer.value ? nextRepeatedError(messages, toRaw(offer.value)) : undefined));
// Once per error, however long it stays up or often it moves.
watch(
  () => offer.value?.key,
  (key) => key && trackUsage("cloud.offer.repeat.shown"),
  { immediate: true },
);

const list = ref<HTMLElement>();

// Only a single container has a lifetime to place a log on; merged and grouped
// views have nothing to measure against, so they say so instead of leaving the
// readout parked at the default 100%.
watchEffect(() => (available.value = containers.value.length === 1));

// Docker leaves finishedAt at the zero time for a container that never stopped.
const isSet = (date: Date) => date.getFullYear() > 1;

// The position is read off one fixed line, the middle of the visible column,
// rather than from whichever rows last crossed an observer's edge. That makes
// it a pure function of the scroll offset: the same spot always gives the same
// value whichever way you scrolled to it, tall rows are measured like any
// other, and nothing resets when rows are appended or older ones load in.
// Blending between the row under the line and the next one keeps it moving
// continuously instead of stepping a row at a time.
function measure() {
  const ul = list.value;
  if (!ul) return;
  const rows = ul.children;
  if (rows.length === 0) return;

  // The sticky header sits over the top of the column when the page scrolls,
  // so the visible logs start at its bottom edge, not at the scroller's.
  const view = ul.closest("[data-scroll-view]");
  const scroller = view?.querySelector("main[data-scrolling]")?.getBoundingClientRect();
  const header = view?.querySelector("[data-scroll-header]")?.getBoundingClientRect();
  const top = Math.max(scroller?.top ?? 0, header?.bottom ?? 0, 0);
  const bottom = Math.min(scroller?.bottom ?? window.innerHeight, window.innerHeight);

  // Rows are in time order, so the last one starting above a line is found
  // by bisection: a handful of layout reads per frame however long the list.
  const rowAt = (y: number) => {
    let lo = 0;
    let hi = rows.length - 1;
    while (lo < hi) {
      const mid = (lo + hi + 1) >> 1;
      if (rows[mid].getBoundingClientRect().top <= y) lo = mid;
      else hi = mid - 1;
    }
    return lo;
  };
  // The rows that load more, at either end, are dated when they were made.
  const firstLine = messages[0] instanceof LoadMoreLogEntry ? 1 : 0;
  const lastLine = rows.length - (messages.length > 1 && messages.at(-1) instanceof LoadMoreLogEntry ? 2 : 1);
  const timeAt = (row: number) => Number(rows[row]?.getAttribute("data-time") || NaN);

  const from = timeAt(Math.max(rowAt(top), firstLine));
  const to = timeAt(Math.min(rowAt(bottom), lastLine));
  const shown = visible.value;
  if (from <= to && (shown?.from.getTime() !== from || shown.to.getTime() !== to)) {
    visible.value = { from: new Date(from), to: new Date(to) };
  }
  if (containers.value.length !== 1) return;

  const line = (top + bottom) / 2;
  const lo = rowAt(line);
  const row = rows[lo];
  const rect = row.getBoundingClientRect();
  const start = Number(row.getAttribute("data-time") || NaN);
  const next = Number(rows[lo + 1]?.getAttribute("data-time") || NaN);
  if (!Number.isFinite(start)) return;
  const through = rect.height > 0 ? Math.min(Math.max((line - rect.top) / rect.height, 0), 1) : 0;
  const time = Number.isFinite(next) ? start + (next - start) * through : start;

  const container = containers.value[0];
  // Only a container that is down for good has an end.
  const end = isStopped(container) && isSet(container.finishedAt) ? container.finishedAt.getTime() : Date.now();
  const span = end - container.created.getTime();
  progress.value = span > 0 ? (time - container.created.getTime()) / span : 1;
  currentDate.value = new Date(time);
}

let frame = 0;
const schedule = () => {
  if (frame) return;
  frame = requestAnimationFrame(() => {
    frame = 0;
    measure();
  });
};
onScopeDispose(() => cancelAnimationFrame(frame));

// Scroll does not bubble, so listening in the capture phase on window hears
// whichever element is scrolling: the page, or this column's own scroller.
useEventListener(window, "scroll", schedule, { capture: true, passive: true });
useResizeObserver(list, schedule);
useMutationObserver(list, schedule, { childList: true });
// A container that stops while you are reading changes its lifetime without
// touching the rows.
watch(() => [containers.value[0]?.state, containers.value[0]?.finishedAt], schedule);
</script>
<style>
/* Safari moves the view a few frames after lines went in above it, which shows as a jump.
   LoadMoreLogItem holds the place there instead. */
@supports (font: -apple-system-body) {
  html:has([data-logs]),
  [data-scrolling] {
    overflow-anchor: none;
  }
}
</style>
<style scoped>
@reference "@/main.css";
/* The list carries dir="ltr": log output reads left to right whatever the UI language,
   so timestamps, levels and columns line up the way every terminal shows them. */
ul {
  font-family: var(--font-mono);
  line-height: 1.55;

  > li {
    /* pl leaves an empty gutter on desktop so the hover actions button has a
       home of its own instead of covering the timestamp. */
    @apply flex px-2 py-1 break-words transition-colors duration-75 last:snap-end md:pr-4 md:pl-9;
    &:last-child {
      scroll-margin-block-end: 5rem;
    }

    /* Written long-hand rather than as odd:/hover: utilities because the order
       below is the whole point: hover has to beat the zebra, and the error tint
       has to beat both. */
    &:nth-child(odd) {
      background-color: color-mix(in oklab, var(--color-base-content) 2.5%, transparent);
    }

    /* Only where a pointer can rest: a tap sticks :hover on until the next tap,
       which left a highlighted row behind every scroll on a phone. */
    @media (hover: hover) {
      &:hover {
        background-color: color-mix(in oklab, var(--color-base-content) 8%, transparent);
      }
    }

    /* Lines read back from Dozzle Cloud carry its colour down the edge, so it stays
       plain where they came from however far up the reader is. */
    &[data-from-cloud] {
      box-shadow: inset 2px 0 var(--color-info);
    }

    &.log-permalink-target {
      @apply bg-secondary/15;
      animation: log-permalink-pulse 1.4s ease-out;
    }
  }

  /* Severity primarily rides on the level rail in LogLevel.vue, so this is a
     hint rather than the signal, and warn does not get one at all: an orange
     wash on a routine retry line was the noisiest thing in the stream. Off by
     choice for anyone who wants the field completely flat. */
  &.highlight-errors > li {
    &[data-log-level="error"],
    &[data-log-level="fatal"] {
      background-color: color-mix(in oklab, var(--color-red) 5%, transparent);
    }

    @media (hover: hover) {
      &[data-log-level="error"]:hover,
      &[data-log-level="fatal"]:hover {
        background-color: color-mix(in oklab, var(--color-red) 12%, transparent);
      }
    }
  }

  &.small {
    @apply text-[0.7em];
  }

  &.medium {
    @apply text-[0.8em];
  }

  &.large {
    @apply text-[1em];
  }

  /* Rows off screen are not laid out or painted, which is most of the work in a long log. Their
     height is a guess until they are first seen, so only where the browser holds the reader's
     place, which Safari does too late, and not for lines that do not wrap: those give the log
     its width. */
  @supports (overflow-anchor: auto) and (not (font: -apple-system-body)) {
    &:not(.disable-wrap) > li {
      content-visibility: auto;
      contain-intrinsic-block-size: auto 2em;
      /* The actions button is taller than a compact row, which would clip it. */
      &:hover {
        content-visibility: visible;
      }
    }
  }

  &.compact {
    > li {
      @apply py-0;
    }

    :deep(.tag) {
      @apply rounded-none;
    }
  }

  /* A soft-wrapped line hangs its continuation past the start of the entry, so
     one long line can never be mistaken for two. Harmless when wrapping is off:
     only continuation lines are indented. `hanging` rather than padding plus a
     negative indent, because a line written in Arabic or Hebrew takes its own
     direction from `plaintext` and starts on the right, where a physical padding
     would push its first word out of the row. */
  :deep(.log-message) {
    text-indent: 1.5ch hanging;
    unicode-bidi: plaintext;
    text-align: left;
  }

  /* An inline-block inherits the hanging indent above, which shifted the match away
     from its own highlight. */
  :deep(mark) {
    @apply bg-secondary inline-block rounded-xs;
    text-indent: 0;
    animation: pops 200ms ease-out;
  }

  :deep(a[rel~="external"]) {
    @apply text-primary underline-offset-4 hover:underline;
  }
}

@keyframes pops {
  0% {
    transform: scale(1.5);
  }
  100% {
    transform: scale(1.05);
  }
}

@keyframes log-permalink-pulse {
  0% {
    background-color: var(--color-secondary);
  }
  100% {
    /* Settle to the resting bg-secondary/15 declared on the .li above. */
    background-color: color-mix(in oklab, var(--color-secondary) 15%, transparent);
  }
}
</style>
