<template>
  <div ref="root" class="flex min-h-px flex-1 content-center justify-center">
    <span
      v-if="isLoading && past === 'cloud'"
      class="text-base-content/70 m-2 flex items-center gap-2 font-sans text-xs"
      data-testid="loading-from-cloud"
    >
      <mdi:cloud-outline class="text-info size-4 motion-safe:animate-pulse" />
      {{ $t("removed-container.loading-from-cloud") }}
    </span>
    <RouterLink
      v-else-if="past === 'offer'"
      to="/settings/cloud"
      class="link link-hover text-base-content/70 m-2 flex items-center gap-2 font-sans text-xs"
      data-testid="cloud-offer"
    >
      <mdi:cloud-outline class="text-info size-4" />
      {{ cloudConfig?.linked ? $t("error.removed-logs-stream") : $t("error.removed-logs-connect") }}
    </RouterLink>
    <span
      v-else-if="waits && !isLoading"
      class="text-base-content/70 m-2 flex items-center gap-2 font-sans text-xs"
      :class="{ 'max-md:mb-24': !logEntry.rememberScrollPosition }"
      data-testid="load-again"
    >
      <template v-if="past === 'failed' && cloudConfig?.linked">{{ $t("removed-container.load-failed") }}</template>
      <button type="button" class="btn btn-xs" @click="loadUnlessBusy()">
        {{
          past === "failed"
            ? $t("button.retry")
            : logEntry.rememberScrollPosition
              ? $t("button.load-older")
              : $t("button.load-newer")
        }}
      </button>
    </span>
    <span v-else class="loading loading-bars loading-md text-primary m-2" v-show="isLoading"></span>
  </div>
</template>
<script lang="ts" setup>
import { LoadMoreLogEntry } from "@/models/LogEntry";

const { logEntry } = defineProps<{
  logEntry: LoadMoreLogEntry;
}>();

const { cloudConfig } = useCloudConfig();
const isLoading = ref(false);
const past = computed(() => logEntry.past);
const waits = computed(() => past.value === "failed" || past.value === "stopped");
const root = ref<HTMLElement>();

// Older lines are asked for this many screens before the reader gets to them.
const AHEAD = logEntry.rememberScrollPosition ? 4 : 0;
// Set where the view scrolls inside the page. The observer looks past its edges only when it is told which box.
const pane = ref<HTMLElement>();
onMounted(() => (pane.value = root.value?.closest<HTMLElement>("[data-scrolling]") ?? undefined));

const scrollerOf = () => root.value?.closest("[data-scrolling]") || document.documentElement;
const boxOf = (scroller: Element) =>
  scroller === document.documentElement ? { top: 0, bottom: window.innerHeight } : scroller.getBoundingClientRect();

const { paused } = useScrollContext();

// Safari says it holds the reader's place too, but does so a few frames late (see LogList).
const supports = (...rule: [string, string]) => !!globalThis.CSS?.supports?.(...rule);
const BROWSER_KEEPS = supports("overflow-anchor", "auto") && !supports("font", "-apple-system-body");

// Elsewhere the view is moved by hand, which stops a swipe that is still gliding. So lines wait
// for it to end; they were asked for well before the reader gets to them.
const STILL_MS = 150;
// A finger resting on the log, or one whose lifting was never heard of.
const RESTING_MS = 1500;
let movedAt = 0;
let touching = false;
useEventListener(
  document,
  ["touchstart", "touchend", "touchcancel"],
  (e: TouchEvent) => {
    touching = e.touches.length > 0;
    movedAt = Date.now();
  },
  { capture: true, passive: true },
);
useEventListener(document, "scroll", () => (movedAt = Date.now()), { capture: true, passive: true });

async function whenStill() {
  if (BROWSER_KEEPS) return;
  while (paused.value && Date.now() - movedAt < (touching ? RESTING_MS : STILL_MS))
    await new Promise((resolve) => setTimeout(resolve, 50));
}

// Containers go back a different way each. Someone reading up must not get to where one is still
// missing, and see its lines go in around them. Undefined while that is far enough off.
function missingAhead(scroller: Element) {
  const whole = paused.value && logEntry.rememberScrollPosition ? logEntry.wholeFrom?.() : undefined;
  const line = whole === undefined ? null : root.value?.closest("ul")?.querySelector(`[id="${whole}"]`);
  const box = boxOf(scroller);
  return line && line.getBoundingClientRect().bottom > box.top - AHEAD * (box.bottom - box.top) ? whole : undefined;
}

// The observer only reports changes, so a load that leaves the row on screen has
// to look for itself.
function inView(scroller: Element) {
  if (!root.value?.isConnected) return false;
  if (missingAhead(scroller) !== undefined) return true;
  const box = boxOf(scroller);
  const row = root.value.getBoundingClientRect();
  return row.bottom > box.top - AHEAD * (box.bottom - box.top) && row.top < box.bottom;
}

async function load() {
  const scroller = scrollerOf();
  // The first row in view is what the reader is looking at: loading starts well before they
  // reach the loader. Older lines can land above it, or merge in by time below the view, and
  // the stream keeps appending at the bottom; only what lands above it should move the view.
  let anchor = root.value?.closest("li")?.nextElementSibling;
  let anchorTop: number | undefined;
  let browserKeeps = false;
  // The reader can have scrolled on while the lines were on their way: what counts is where they are now.
  const takePlace = () => {
    const { top } = boxOf(scroller);
    while (anchor?.nextElementSibling && anchor.getBoundingClientRect().bottom <= top)
      anchor = anchor.nextElementSibling;
    anchorTop = anchor?.getBoundingClientRect().top;
    // Away from the top the browser holds the place itself, and moving the view by hand would cut a swipe short.
    browserKeeps = BROWSER_KEEPS && scroller.scrollTop > 0;
  };
  logEntry.beforeInsert = takePlace;
  logEntry.whenStill = whenStill;
  const list = root.value?.closest("ul");
  const rowsBefore = list?.childElementCount;
  isLoading.value = true;
  let more: boolean | "start" = false;
  try {
    more = await logEntry.loadMore();
  } catch (err) {
    console.error(err);
  } finally {
    // Nothing went in, but the reader can have moved all the same.
    if (anchorTop === undefined) takePlace();
    isLoading.value = false;
  }
  await nextTick();
  // With folding on, older repeats of the top line join its run, which redraws
  // that row as a new element; a run shows its newest line, so the row keeps its
  // id. A replaced window took the anchor away for good, and its own scroll
  // position stands. The last page swaps this row for the start edge but keeps
  // the anchor, so that page still holds the reader's place.
  const current = anchor?.isConnected ? anchor : anchor?.id ? document.getElementById(anchor.id) : null;
  const kept = browserKeeps && current === anchor;
  // Following live, the view stays at the newest line instead.
  if (paused.value && logEntry.rememberScrollPosition && current && anchorTop !== undefined && !kept) {
    scroller.scrollTop += current.getBoundingClientRect().top - anchorTop;
  }
  // With folding on, a page of older repeats only grows the top run's ×N. No row
  // was added, so the next page would be the same, all the way back to the start.
  // A load that only found a container's start lets the next one page another.
  const added = list?.childElementCount !== rowsBefore;
  if ((more === "start" || (more && added)) && inView(scroller)) await load();
}

// Covers the loads that follow one another too, not just the one in flight.
let busy = false;
async function loadUnlessBusy() {
  if (busy) return;
  busy = true;
  try {
    await load();
  } finally {
    busy = false;
  }
}
// Once per line: a load that got no further would only be asked again at every scroll.
let asked: number | undefined;
const loadAhead = useThrottleFn(
  () => {
    const missing = busy || waits.value ? undefined : missingAhead(scrollerOf());
    if (missing === undefined || missing === asked) return;
    asked = missing;
    loadUnlessBusy();
  },
  100,
  true,
);
useEventListener(document, "scroll", loadAhead, { capture: true, passive: true });
useIntersectionObserver(
  root,
  async (entries) => {
    if (entries[0].intersectionRatio > 0 && !waits.value) await loadUnlessBusy();
  },
  { root: pane, rootMargin: `${AHEAD * 100}% 0px 0px` },
);
</script>

<style scoped></style>
