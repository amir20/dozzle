import { ShallowRef, type Ref } from "vue";

import debounce from "lodash.debounce";
import {
  type LogEvent,
  type LogMessage,
  LogEntry,
  asLogEntry,
  ContainerEventLogEntry,
  ComplexLogEntry,
  DeployLogEntry,
  LoadMoreLogEntry,
  RangeEdgeLogEntry,
} from "@/models/LogEntry";
import { momentOf, timeRangeRoute } from "./timeRange";
import { useMomentLogs } from "./momentLogs";
import { type App, spansHosts } from "@/models/appKey";
import type { RemovedContainer } from "@/types/generated/container";
import { pastLog, type PastPage, usePastContainers } from "@/composable/containers/pastContainers";
import { useMetricsClock, windowClock } from "@/composable/cloud/metricsTime";
import { useCloudSearchHandoff } from "@/composable/cloud/cloudLogSearch";
import { Container } from "@/models/Container";
import { parseMessage } from "./loadBetween";
import { mergeByTime, useLogLoader } from "./logLoader";
import { appendBatch, newerThanOnScreen, newestOnScreen, notOnScreen, startsAfterGap } from "./logWindow";
import { typedEvents } from "@/utils/events";
import type { ContainerUpdate } from "@/models/ContainerUpdate";
import {
  MARKER_START_SLACK_MS,
  firstLineByContainer,
  insertMarker,
  repositionMarkers,
  windowReachesUpdate,
} from "./updateMarkers";
import { showAllContainers } from "@/stores/settings";

const { isSearching, appliedSearchFilter } = useSearchFilter();

/** One container, or many on any hosts, each named as `container=<host>/<id>`. */
export function containersStreamUrl(containers: Container[]) {
  const query = new URLSearchParams();
  appendContainerRefs(query, containers);
  return `/api/containers/logs/stream?${query}`;
}

export function useContainerStream(container: Ref<Container>): LogStreamSource {
  return useLogStream(
    computed(() => containersStreamUrl([container.value])),
    container,
  );
}

/**
 * Every copy of an app, or every container of a group of them. The server adds the ones that start while it is open, so an
 * update neither changes the url nor starts the view over.
 */
export function useAppStream(app: Ref<App>, hidden: Ref<ReadonlySet<string>>): LogStreamSource {
  // Read once: an app opened with nothing running shows what stopped, and keeps to it.
  const stopped = !app.value.copies.some((c) => c.state === "running");
  const { past, load } = usePastContainers(app);
  return useLogStream(
    computed(() => {
      if (app.value.group) return app.value.group.stream;
      const query = new URLSearchParams({ app: app.value.key });
      // Only these ask: elsewhere the sidebar toggle would start the log over for nothing.
      if (spansHosts(app.value.key) && (stopped || showAllContainers.value)) query.set("all", "1");
      return `/api/apps/logs/stream?${query}`;
    }),
    computed(() => (app.value.copies.length === 1 ? app.value.copies[0] : undefined)),
    {
      // A group holds on to a container picked by hand after it is gone, and one that is fails the whole read.
      containers: computed(() => app.value.all.filter((c) => c.state !== "deleted" && !hidden.value.has(c.id))),
      hidden,
      past: async () => {
        await load();
        return past.value.filter((r) => !hidden.value.has(r.id));
      },
    },
  );
}

export type SearchStatus = {
  active: boolean;
  done: boolean;
  matches: number;
  scannedTo?: string;
  /** Share of the long read done so far, from 0 to 1. */
  progress?: number;
  reason?: "capped" | "exhausted";
};

export type LogStreamSource = ReturnType<typeof useLogStream>;

// What a log stream (/api/containers/logs/stream and its siblings) sends by name.
// Log lines themselves arrive as unnamed messages and are not in here.
type LogStream = {
  "container-event": { actorId: string; name: "container-stopped" | "container-started"; time: string };
  "container-update": ContainerUpdate;
  "logs-backfill": LogEvent[];
  "search-status": Omit<SearchStatus, "active">;
};

// `history` is what older lines are read from, when that is more than what streams:
// containers still here, and removed ones whose lines Dozzle Cloud kept. `hidden` are the
// ones left out.
type History = {
  containers: Ref<Container[]>;
  hidden: Ref<ReadonlySet<string>>;
  past: () => Promise<RemovedContainer[]>;
};

// Hosts answer a few milliseconds apart. Only lines older than this are late.
const LATE_MS = 1000;
// While a log opens the copies answer one after another, so any older line is late.
const OPENING_MS = 3000;
// What a log of several containers opens with, as many as Docker sends of one.
const OPENING_LINES = 100;
// Older lines wait this long for the copies' own, which come in more than one piece, and for one that sends nothing.
const SETTLE_MS = 300;
const ANSWER_MS = 1000;

function useLogStream(url: Ref<string>, container?: Ref<Container | undefined>, history?: History) {
  const messages: ShallowRef<LogEntry<LogMessage>[]> = shallowRef([]);
  // A plain array, not a ref: nothing renders the buffer, and rebuilding a new
  // array per arriving line turned the ~100-line opening burst into O(n^2)
  // copies right when the view is trying to paint for the first time.
  let buffer: LogEntry<LogMessage>[] = [];
  const opened = ref(false);
  const loading = ref(true);
  const error = ref(false);
  const searchStatus = ref<SearchStatus>({ active: false, done: false, matches: 0 });
  const { paused: scrollingPaused } = useScrollContext();
  const { hasComplexLogs, loadingMore, containers, timeRange, caughtUp, streamConfig, levels } = useLoggingContext();
  const { available: cloudKeepsLogs } = useCloudSearchHandoff();
  const canOffer = config.enableCloud && config.canLinkCloud;
  const router = useRouter();
  const { t } = useI18n();
  const { showToast } = useToast();
  const clockWithDay = useMetricsClock(windowClock("7d"));
  // "Live, from 15 minutes ago": the tail starts there and loading older stops there.
  // Only a single container's view carries one.
  const floor = computed(() =>
    container?.value && timeRange.value.kind === "since" ? timeRange.value.since : undefined,
  );
  // Read once: another moment is another view.
  const at = momentOf(timeRange.value);
  let initial = true;
  let openedAt = 0;
  // The first line trimOpening left. A replay must not bring back what it took.
  let openedFrom = 0;
  // Someone went on to older lines, so the top of the log is theirs from then on.
  let readingOlder = false;
  // Whether the window still holds that moment.
  let anchored = true;
  // Where the stream took over from a view that read on from the past.
  let replayFrom: Date | undefined;
  // Set while a reconnected stream replays lines the view already shows.
  let resuming: ((entry: LogEntry<LogMessage>) => boolean) | null = null;
  let afterGap: ((entry: LogEntry<LogMessage>) => boolean) | null = null;
  let sortNext = false;
  // Update markers whose container's start the window has not reached yet. One is
  // dated when its container started, which for a container updated yesterday is far
  // above the opening tail; placed there, it would claim the lines in between and
  // become the oldest thing on screen. It waits here instead, until the lines around
  // its update are loaded.
  let pendingMarkers: DeployLogEntry[] = [];

  const params = useLogFilterParams();

  const allContainers = computed(() => (container?.value ? [container.value] : containers.value));
  // The alert layer — dedupe state, the 15s poll, and the merge itself — lives
  // in useAlertMerger, shared with the historical view. All the stream has to
  // do is say when it has assembled a new window.
  const { loadOlderLogs, loadSkippedLogs, withAlerts, decorateWithAlerts, windowTrimmed } = useLogLoader(
    messages,
    history?.containers ?? allContainers,
    params,
    loadingMore,
    {
      readPast: history && ((row) => readPast(row, history.past)),
      floor,
      opening: openingDone,
      loadedOlder: (reachedStart) => {
        messages.value = repositionMarkers(messages.value);
        settleMarkers({ reachedStart });
      },
      anchor: () => (anchored ? at : undefined),
      markersTrimmed: (markers) => {
        anchored = false;
        olderThanMoment = undefined;
        pendingMarkers.push(...markers);
      },
      startEdge: () => {
        const start = floor.value!;
        const earlier = (ms: number) => () =>
          router.replace(
            timeRangeRoute(container!.value!.id, { kind: "since", since: new Date(start.getTime() - ms) }),
          );
        return new RangeEdgeLogEntry(start, "start", [
          { label: "5m", run: earlier(5 * 60_000) },
          { label: "15m", run: earlier(15 * 60_000) },
          { label: "1h", run: earlier(60 * 60_000) },
        ]);
      },
    },
  );

  // The server filters its own lines; Cloud's are filtered here. A search stays with what
  // the server can search.
  function readPast(row: LoadMoreLogEntry, past: History["past"]) {
    if (appliedSearchFilter.value || floor.value) return async () => ({ lines: [], more: false });
    if (!cloudKeepsLogs.value)
      return async () => {
        // Offered only where a container is known to have gone and taken its lines with it.
        if (canOffer && (await past()).length > 0) row.past = "offer";
        return { lines: [], more: false };
      };
    row.past = "cloud";
    // Opened on a moment, the first of these goes on from where that did.
    const from = olderThanMoment;
    olderThanMoment = undefined;
    return from ?? pastLog(past, shown).backFrom(anchored ? at : undefined);
  }

  let olderThanMoment: (() => Promise<PastPage>) | undefined;
  /** What a view opened on a moment reads of the containers that are gone. */
  function pastAround(at: Date) {
    if (!history) return undefined;
    const { onFrom, backFrom } = pastLog(history.past, shown);
    // As in readPast: a search stays with what the server can search.
    const reads = () => cloudKeepsLogs.value && !appliedSearchFilter.value;
    return {
      onFrom: async (from: Date) => {
        if (!reads()) return { lines: [] };
        if ((await history.past()).length > 0) loadingMore.value = "cloud";
        return onFrom(from);
      },
      older: async () => {
        if (!reads()) return { lines: [], more: false };
        olderThanMoment = backFrom(at);
        return olderThanMoment();
      },
    };
  }
  const shown = (line: LogEntry<LogMessage>) =>
    (line.std === "stderr" ? streamConfig.value.stderr : streamConfig.value.stdout) &&
    levels.value.has(line.level ?? "unknown");

  const canLoadOlder = () => Boolean(container?.value) || containers.value.length > 0;

  // The window under its load-more row: the one on screen, or a new one if it has
  // none yet. The row is dated now, so it is held out of the merge.
  function withLoader(
    window: LogEntry<LogMessage>[],
    merge: (lines: LogEntry<LogMessage>[]) => LogEntry<LogMessage>[],
  ): LogEntry<LogMessage>[] {
    const [first] = window;
    if (first instanceof LoadMoreLogEntry) return [first, ...merge(window.slice(1))];
    const head = canLoadOlder() ? [new LoadMoreLogEntry(new Date(), loadOlderLogs)] : [];
    return [...head, ...merge(window)];
  }

  function flushNow() {
    // Only merged views need this. A single container's stream already arrives in
    // order, and sorting it would reorder stdout against stderr, which are separate
    // pipes the daemon can stamp out of delivery order. With several containers a
    // batch is genuinely interleaved, and sorting every one of them (not just the
    // first) is what lets the opening window be short.
    // A resumed search also lands here once, with matches from the gap mixed into the live tail.
    if (initial || sortNext || allContainers.value.length > 1) {
      buffer.sort((a, b) => a.date.getTime() - b.date.getTime());
    }
    sortNext = false;
    let batch = buffer;
    buffer = [];

    // The first batch that fits opens the view, headed by the load-more row, and
    // is the only one that triggers an immediate alert pass; after that the poll
    // owns the cadence, so log volume cannot drive request volume.
    // An opening burst over maxLogs is still the opening: it has to end `initial`
    // too, or the next small batch lands here and replaces the window it kept.
    const wasInitial = initial;
    initial = false;
    if (wasInitial) openedAt = Date.now();
    // A Swarm node that comes back sends what its tasks wrote while it was not known, and a copy
    // can answer after the log opened with the others. Both belong between the lines on screen.
    if (!wasInitial && history && history.containers.value.length > 1 && !scrollingPaused.value) {
      // A host whose clock is ahead must not make every line of the others late.
      const newest = Math.min(newestOnScreen(messages.value), Date.now());
      const before = newest - (Date.now() - openedAt < OPENING_MS ? 0 : LATE_MS);
      const late = batch.filter((l) => l.date.getTime() < before);
      if (late.length > 0) {
        batch = batch.filter((l) => l.date.getTime() >= before);
        messages.value = repositionMarkers(withLoader(messages.value, (lines) => mergeByTime(lines, late)));
      }
    }
    const overflows = messages.value.length + batch.length > config.maxLogs;
    const paused = scrollingPaused.value === true;
    if (wasInitial && !overflows) {
      // A search's backfill can get here first, so what is on screen stays.
      messages.value = withLoader(messages.value, (lines) => mergeByTime(lines, batch));
    } else {
      const appended = appendBatch(messages.value, batch, {
        maxLogs: config.maxLogs,
        paused,
        loadSkipped: loadSkippedLogs,
      });
      // Trimming takes the top of the window, and the load-more row with it, leaving
      // no way back to the lines it just dropped. The row is a new one because the old
      // one may remember a start that is no longer on screen.
      const trimmed = overflows && !paused;
      // The trim cuts from the top, so what it took is this many rows off the front.
      // It keeps the old row's id, so it stays the same row on screen: with folding on
      // the whole window can be one row, and a new one would load as it mounts, on
      // every flush.
      const [top] = messages.value;
      const since = top instanceof LoadMoreLogEntry ? top.date : new Date();
      if (trimmed) windowTrimmed(messages.value.slice(0, messages.value.length + batch.length - appended.length));
      messages.value = trimmed && canLoadOlder() ? [new LoadMoreLogEntry(since, loadOlderLogs), ...appended] : appended;
    }
    settleMarkers({ opening: wasInitial });
    trimOpening();
    if (wasInitial) decorateWithAlerts();
  }

  // Every container sends its last lines, and together they are many screens nobody asked for.
  // The newest of them all open the log; the rest load like any older lines.
  function trims() {
    const several = (history?.containers ?? allContainers).value.length > 1;
    if (at || readingOlder || !several || scrollingPaused.value || Date.now() - openedAt >= OPENING_MS) return false;
    // A search, or a level left out, brings older lines on purpose.
    return !appliedSearchFilter.value && levels.value.size === allLevels.length;
  }

  // Older lines that load while the opening is still being cut would be cut off again.
  async function openingDone(row: LoadMoreLogEntry) {
    const answering = () => {
      const open = Date.now() - openedAt;
      if (open < SETTLE_MS) return true;
      // More than it opens with: some copy may still send its own. A short log is not kept waiting as long.
      if (open >= ANSWER_MS && messages.value.length <= OPENING_LINES) return false;
      const answered = new Set(messages.value.map((m) => m.containerID));
      return !(history?.containers ?? allContainers).value.every((c) => answered.has(c.id));
    };
    while (messages.value[0] === row && trims() && answering()) await new Promise((resolve) => setTimeout(resolve, 50));
    if (messages.value[0] === row) readingOlder = true;
  }

  function trimOpening() {
    if (!trims()) return;
    const [top, ...lines] = messages.value;
    if (!(top instanceof LoadMoreLogEntry) || lines.length <= OPENING_LINES) return;
    windowTrimmed(lines.slice(0, -OPENING_LINES));
    const kept = lines.slice(-OPENING_LINES);
    openedFrom = kept[0].date.getTime();
    // The same row: older lines may already be waiting for it.
    messages.value = [top, ...kept];
  }

  const sameUpdate = (marker: DeployLogEntry) => (m: LogEntry<LogMessage>) =>
    m instanceof DeployLogEntry && m.updateKey === marker.updateKey;

  // Places each waiting marker the window now reaches. reachedStart names the
  // containers whose every line back to their start has been loaded.
  function settleMarkers({ opening = false, reachedStart }: { opening?: boolean; reachedStart?: Set<string> } = {}) {
    if (pendingMarkers.length === 0) return;
    const first = firstLineByContainer(messages.value);
    const ready: DeployLogEntry[] = [];
    pendingMarkers = pendingMarkers.filter((marker) => {
      // Dozzle Cloud's copy of the update got there first, merged with the lines.
      if (messages.value.some(sameUpdate(marker))) return false;
      // A container with no line yet: the opening window has nothing older to wait
      // for, and one just updated has only lines to come.
      const silent =
        !first.has(marker.containerID) && (opening || Date.now() - marker.date.getTime() <= MARKER_START_SLACK_MS);
      const reached = reachedStart?.has(marker.containerID) || windowReachesUpdate(marker, first) || silent;
      if (reached) ready.push(marker);
      return !reached;
    });
    if (ready.length > 0) messages.value = ready.reduce(insertMarker, messages.value);
  }

  const flushBuffer = useAdaptiveFlush(flushNow, () => initial);
  let es: EventSource | null = null;
  const reconnect = useSseReconnect({
    // A view still reading the past has no stream to bring back.
    connect: () => caughtUp.value && connect({ clear: false }),
    source: () => es,
    // The server pings every 5 seconds.
    staleAfter: 20_000,
    onClosed: checkSession,
  });

  function close() {
    if (es) {
      es.close();
      es = null;
    }
  }

  function clearMessages() {
    flushBuffer.cancel();
    messages.value = [];
    buffer = [];
    openedFrom = 0;
    readingOlder = false;
    pendingMarkers = [];
    olderThanMoment = undefined;
  }

  const urlWithParams = computed(() => {
    const query = new URLSearchParams(params.value);
    if (floor.value) query.set("since", floor.value.toISOString());
    return withBase(`${url.value}${url.value.includes("?") ? "&" : "?"}${query.toString()}`);
  });

  // Every connect replays each container's tail. A fresh one (first open, or the url
  // changed) starts the view over. A reconnect keeps what is on screen and drops the
  // replayed lines it already has, so a dropped stream is a hiccup rather than a view
  // that blanks and refills.
  function markResuming() {
    flushBuffer.flush();
    // A view fed only by backfill never flushed, and would still treat the next batch
    // as the opening one that replaces the window.
    initial = false;
    const newer = newerThanOnScreen(messages.value);
    resuming = (line) => line.date.getTime() >= openedFrom && newer(line);
    // With a search or a level left out nothing is replayed: the backfill brings what was missed.
    const narrowed = appliedSearchFilter.value || levels.value.size < allLevels.length;
    afterGap = narrowed ? null : startsAfterGap(messages.value, replayFrom);
  }

  const moment =
    at &&
    useMomentLogs({
      at,
      messages,
      containers: history?.containers ?? allContainers,
      params,
      loadingMore,
      loadOlderLogs,
      withAlerts,
      past: pastAround(at),
      reopen: openMoment,
      startsLater(oldest) {
        if (isSearching.value || oldest.getTime() - at.getTime() < 60_000) return;
        const time = clockWithDay.value.format(oldest);
        showToast({ type: "info", message: t("time-range.oldest-line", { time }) }, { expire: 6000 });
      },
      goLive(since) {
        caughtUp.value = true;
        replayFrom = since;
        connect({ clear: false });
        decorateWithAlerts();
      },
    });

  function openMoment() {
    close();
    clearMessages();
    opened.value = false;
    loading.value = true;
    void moment?.open();
  }

  function connect({ clear } = { clear: true }) {
    close();
    if (clear) {
      replayFrom = undefined;
      anchored = false;
    }
    if (clear || (messages.value.length === 0 && buffer.length === 0)) {
      clearMessages();
      resuming = null;
      opened.value = false;
      loading.value = true;
      initial = true;
    } else {
      markResuming();
    }
    error.value = false;
    searchStatus.value = { active: isSearching.value, done: false, matches: 0 };
    // Keeps older lines out of the replay, of every reconnect too. A container with none on
    // screen would otherwise send its last ones, however old, to the bottom of the view.
    es = new EventSource(
      urlWithParams.value + (replayFrom ? `&since=${encodeURIComponent(replayFrom.toISOString())}` : ""),
    );
    es.addEventListener("ping", () => reconnect.onActivity());
    const on = typedEvents<LogStream>(es, parseLogJson);
    on("container-event", (event) => {
      const containerEvent = new ContainerEventLogEntry(
        event.name == "container-started" ? "Container started" : "Container stopped",
        event.actorId,
        new Date(event.time),
        event.name,
      );

      // A stopped container answers every connect with its stop, stamped when it
      // stopped. Before a "since" floor it is not part of the window, and it would
      // hide the empty state that offers the nearest lines. On a reconnect it is the
      // row already on screen.
      if (floor.value && containerEvent.date < floor.value) return;
      const sameEvent = (m: LogEntry<LogMessage>) =>
        m instanceof ContainerEventLogEntry &&
        m.id === containerEvent.id &&
        m.containerID === containerEvent.containerID &&
        m.event === containerEvent.event;
      if (messages.value.some(sameEvent) || buffer.some(sameEvent)) return;

      buffer.push(containerEvent);
      flushBuffer();
      flushBuffer.flush();
    });

    // The update that created a container, dated when it started. It can come
    // before or after the container's lines, from a host that answers slower than
    // the tail. A reconnect sends it again; the copy on screen is kept, with any
    // verdict it has gained.
    on("container-update", (update) => {
      const marker = new DeployLogEntry(update, new Date(update.at));
      if (Number.isNaN(marker.date.getTime())) return;
      if (floor.value && marker.date < floor.value) return;
      const same = sameUpdate(marker);
      if (messages.value.some(same) || buffer.some(same) || pendingMarkers.some(same)) return;

      pendingMarkers.push(marker);
      flushBuffer();
    });

    on("logs-backfill", (data) => {
      // Without those left out, before they take room in the window.
      let logs = data
        .map((e) => asLogEntry(e))
        .filter((l) => !history?.hidden.value.has(l.containerID))
        .filter(notOnScreen(messages.value));
      if (resuming) {
        // A search streams live from the moment it connects, so after a resume the
        // backfill carries the matches written while the stream was down. Those belong
        // at the bottom with the live tail, not above everything.
        // The walk is by time across every container, so the cutoff is the view's
        // newest line rather than each container's.
        const newest = newestOnScreen(messages.value);
        const gap = logs.filter((l) => l.date.getTime() > newest);
        logs = logs.filter((l) => l.date.getTime() <= newest);
        if (gap.length > 0) {
          buffer.push(...gap);
          sortNext = true;
          flushBuffer();
        }
      }
      // Older matches may be there even when all of these are from a copy left out.
      if (data.length === 0) return;
      // A narrowed stream's history arrives only here, so on a quiet container no
      // live line ever flushes to put the load-more row on top.
      messages.value = repositionMarkers(withLoader(messages.value, (lines) => mergeByTime(lines, logs)));
      settleMarkers();
      decorateWithAlerts();
    });

    on("search-status", (data) => {
      searchStatus.value = {
        active: !data.done,
        done: data.done,
        matches: data.matches,
        scannedTo: data.scannedTo,
        progress: data.progress,
        reason: data.reason,
      };
    });

    es.onmessage = (e) => {
      if (e.data) {
        const entry = parseMessage(e.data);
        // Before it takes room in the window.
        if (history?.hidden.value.has(entry.containerID)) return;
        // Lines are missing in between: start over from the latest ones, with older ones a scroll away.
        // shortcut: a reader scrolled up keeps their place and the gap goes unmarked; fill it with
        // loadBetween if that is reported.
        if (resuming && afterGap?.(entry) && !scrollingPaused.value) return connect({ clear: true });
        if (resuming && !resuming(entry)) return;
        buffer.push(entry);
        flushBuffer();
      }
    };
    es.onerror = () => {
      error.value = true;
      // The browser may retry on its own (CONNECTING), and that stream replays the tail
      // too. When it has given up (CLOSED), useSseReconnect opens a new one.
      if (messages.value.length > 0 || buffer.length > 0) markResuming();
      reconnect.onError();
    };
    es.onopen = () => {
      reconnect.onOpen();
      // The row for older lines can be there, and load, before any line is.
      if (initial) openedAt = Date.now();
      loading.value = false;
      opened.value = true;
      error.value = false;
      // A new container with nothing to show yet still has the one before it to go back to.
      if (history && messages.value.length === 0 && !isSearching.value)
        messages.value = withLoader([], (lines) => lines);
    };
  }

  if (history) {
    const { hidden, containers } = history;
    // At once, whichever way a line got in: the window is full of lines the reader can see.
    watch(
      [messages, hidden],
      ([lines, ids]) => {
        if (ids.size > 0 && lines.some((l) => ids.has(l.containerID)))
          messages.value = lines.filter((l) => !ids.has(l.containerID));
      },
      { flush: "sync" },
    );
    // The lines of a copy shown again are not in the window, so it opens anew, as for a filter.
    watch(hidden, (_, before) => containers.value.some((c) => before.has(c.id)) && open());
  }

  const open = () => (caughtUp.value ? connect() : openMoment());
  watch(urlWithParams, open, { immediate: true });

  // The lines around the moment are in: show them without waiting for a stream, which with
  // lines up to now is only just opening.
  watch(messages, () => {
    if (moment && messages.value.length > 0) {
      loading.value = false;
      opened.value = true;
    }
  });

  onScopeDispose(() => {
    reconnect.dispose();
    close();
    flushBuffer.cancel();
  });

  watch(messages, () => {
    if (messages.value.length > 1) {
      hasComplexLogs.value = messages.value.some((m) => m instanceof ComplexLogEntry);
    }
  });

  return {
    messages,
    opened,
    error,
    loading,
    searchStatus,
  };
}

// Two cadences. Steady state batches hard so a chatty container can't drive a
// render per line. The opening burst gets a much tighter window instead: the
// skeleton stays up until the first flush, so the 250ms/1000ms pair spent up
// to a full second showing nothing on a view whose logs had already arrived.
function useAdaptiveFlush(fn: () => void, isInitial: () => boolean) {
  const initialFlush = debounce(fn, 50, { maxWait: 150 });
  const steadyFlush = debounce(fn, 250, { maxWait: 1000 });
  return Object.assign(() => (isInitial() ? initialFlush() : steadyFlush()), {
    cancel: () => {
      initialFlush.cancel();
      steadyFlush.cancel();
    },
    flush: () => {
      initialFlush.flush();
      steadyFlush.flush();
    },
  });
}
