<template>
  <section :class="{ 'h-screen min-h-0': scrollable }" class="flex flex-col" data-scroll-view>
    <header
      v-if="$slots.header"
      ref="scrollableHeader"
      data-scroll-header
      data-testid="scrollable-header"
      class="border-base-content/10 bg-base-200 max-md:frosted sticky top-0 z-20 border-b py-0.5 shadow-[1px_1px_2px_0_rgb(0,0,0,0.05)] md:py-2"
    >
      <!-- A phone has no sidebar and no tab bar over a log view, so the way out is here. -->
      <div v-if="showBack" class="flex items-start">
        <MobileBackButton class="ms-0.5 -me-1" />
        <!-- The title row is as tall as the button, so they line up with the volume strip below too. -->
        <div class="min-w-0 flex-1 [&>:first-child]:min-h-10"><slot name="header"></slot></div>
      </div>
      <slot v-else name="header"></slot>
    </header>
    <!-- Fixed and centred on the measured log column: `main` is only the
         scroller when `scrollable` is set, so sticky would fail on the pages
         where the document scrolls instead, and a split pane means the column
         is not the window either. -->
    <div
      class="pointer-events-none fixed z-20 flex -translate-x-1/2 justify-center max-md:hidden"
      :style="readoutStyle"
    >
      <ScrollProgress
        :indeterminate="loadingMore"
        :show="scrollContext.paused && (loadingMore || (isScrolling && scrollContext.available && !counted))"
        :available="scrollContext.available"
        :progress="scrollContext.progress"
        :date="scrollContext.currentDate"
      />
    </div>
    <LogScrollbar
      v-if="counted"
      :volume="counted"
      :now="page!.now.value"
      :deploys="page!.deploys.value"
      :moving="isScrolling"
      :top="Math.max(headerBounds.bottom.value, 0)"
      :right="mainBounds.right.value"
    />
    <main ref="scrollableMain" :data-scrolling="scrollable ? true : undefined" class="min-h-75 snap-y overflow-auto">
      <!-- The find box floats over the top of this column, so the list starts below
           it while it is open and sitting where it opened. -->
      <div
        ref="scrollableContent"
        :style="{ paddingTop: searchOverlayHeight ? `${searchOverlayHeight}px` : undefined }"
      >
        <slot></slot>
      </div>

      <div ref="scrollObserver" class="h-px"></div>
    </main>

    <div class="me-16 text-end" v-if="!historical">
      <transition name="fade">
        <button
          class="icon-btn btn btn-primary text-primary-content fixed bottom-[calc(1.25rem+env(safe-area-inset-bottom))] rounded-sm p-3 shadow-sm transition-colors md:bottom-8"
          :class="hasMore ? 'btn-secondary animate-bounce-fast text-secondary-content' : ''"
          @click="caughtUp ? scrollToBottom() : jumpToLive()"
          v-show="scrollContext.paused"
          :aria-label="$t('button.live-logs')"
        >
          <mdi:chevron-double-down />
        </button>
      </transition>
    </div>
  </section>
</template>

<script lang="ts" setup>
import { appPageKey } from "@/composable/logs/appPage";
import { isEmptyHistogram } from "@/composable/logs/logHistogram";

const { scrollable = false, ownsViewContext = true } = defineProps<{
  scrollable?: boolean;
  /** False for a pinned column, which is a second view of some other
   *  container: the assistant should follow the primary viewer, not it. */
  ownsViewContext?: boolean;
}>();

// A pinned column is a second view beside the main one, never the page itself.
const showBack = computed(() => isMobile.value && ownsViewContext);

// The page scrolls, and what its app logged over everything available is known.
const page = inject(appPageKey, undefined);
const counted = computed(() => {
  const volume = scrollable ? undefined : page?.volume?.value;
  return volume && !isEmptyHistogram(volume) ? volume : undefined;
});

const hasMore = ref(false);
const scrollObserver = ref<HTMLElement>();
const scrollableContent = ref<HTMLElement>();
const scrollableMain = ref<HTMLElement>();
const scrollableHeader = ref<HTMLElement>();

// Overlay-scrollbar behaviour: the readout shows while the user is moving and
// for a second after they stop, then fades out, so a paused stream is never
// left without its position but an opaque panel is never parked over the logs
// either. Both scrollers are watched because only one of them moves,
// depending on whether this view owns its scrolling.
//
// The hold is ours rather than `useScroll`'s `isScrolling`: that flag also
// listens for the native `scrollend` event, which is dispatched undebounced
// and so ignores `idle` entirely. In a browser that fires `scrollend` (Chrome)
// it drops the instant the gesture settles and takes the readout with it.
// Watching the offset and letting the flag expire on its own keeps the timing
// where this component can set it.
const SCROLL_HOLD = 1000;
// This close to the newest line still counts as following it.
const END_MARGIN = 4;
// How far down the view was when it last followed the newest line.
let followedTo = 0;
// Which of the two scrolls depends on whether this view owns its scrolling.
const scrolledTo = () => window.scrollY + (scrollableMain.value?.scrollTop ?? 0);
const endInView = () => (scrollObserver.value?.getBoundingClientRect().top ?? 0) <= window.innerHeight + END_MARGIN;
const { y: yMain } = useScroll(scrollableMain);
const { y: yWindow } = useScroll(window);
const isScrolling = refAutoReset(false, SCROLL_HOLD);
watch([yMain, yWindow], () => {
  isScrolling.value = true;
  // Also when the log got shorter and the browser moved the view up to its new end.
  if (!scrollContext.paused && endInView()) followedTo = scrolledTo();
});

const mainBounds = useElementBounding(scrollableMain);
const headerBounds = useElementBounding(scrollableHeader);
const readoutStyle = computed(() => ({
  left: `${mainBounds.left.value + mainBounds.width.value / 2}px`,
  // The header is sticky, so its bottom edge is where the logs actually start
  // once the page has scrolled past the top of the column.
  top: `${Math.max(headerBounds.bottom.value, mainBounds.top.value) + 8}px`,
}));

const scrollContext = provideScrollContext();

const { loadingMore, historical, caughtUp } = useLoggingContext();
provideViewContextOwner(ownsViewContext);
if (ownsViewContext) publishViewContext(buildViewContext(scrollContext));

const { isSearching, searchOverlayHeight } = useSearchFilter();
// On a phone a search leaves the view where it is.
const follows = () => !scrollContext.paused && !(isMobile.value && isSearching.value);
if (!historical.value) {
  // Reading on from the past, the bottom is only the end of a page. Following starts at now.
  scrollContext.paused = !caughtUp.value;
  const { resume } = useIntersectionObserver(
    scrollObserver,
    ([entry]) => {
      const atEnd = entry.intersectionRatio > 0;
      if (atEnd) followedTo = scrolledTo();
      // Lines, or a strip that shows up above them, can push the end out of view too. Only
      // scrolling up stops following.
      if (!atEnd && follows() && scrolledTo() >= followedTo) scrollToBottom();
      else scrollContext.paused = !atEnd;
    },
    { threshold: [0, 1], rootMargin: `${END_MARGIN}px 0px`, immediate: caughtUp.value },
  );
  watch(caughtUp, resume, { flush: "post" });
  // Lines that wrap anew on a fold or a turn, and the room the find box takes above them.
  useResizeObserver(scrollableContent, () => follows() && scrollToBottom(), { box: "border-box" });

  useMutationObserver(
    scrollableContent,
    (records) => {
      if (isMobile.value && isSearching.value) return;
      if (!scrollContext.paused) {
        scrollToBottom();
      } else {
        const record = records[records.length - 1];
        const children = (record.target as HTMLElement).children;
        if (children[children.length - 1] == record.addedNodes[record.addedNodes.length - 1]) {
          hasMore.value = true;
        }
      }
    },
    { childList: true, subtree: true },
  );
}

const route = useRoute();
const router = useRouter();
// Opens the page again without its moment, rather than loading everything in between.
function jumpToLive() {
  const { at: _, logId: __, ...query } = route.query;
  router.replace({ path: route.path, query });
}

function scrollToBottom(behavior: "auto" | "smooth" = "auto") {
  scrollObserver.value?.scrollIntoView({ behavior });
  followedTo = scrolledTo();
  hasMore.value = false;
}
</script>
<style scoped>
.fade-enter-active,
.fade-leave-active {
  @apply transition-opacity;
}

.fade-enter-from,
.fade-leave-to {
  @apply opacity-0;
}
</style>

<style>
.splitpanes__pane {
  overflow: unset !important;
}
</style>
