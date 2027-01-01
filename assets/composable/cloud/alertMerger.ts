import { ShallowRef, type MaybeRefOrGetter, type Ref } from "vue";
import {
  type LogMessage,
  LogEntry,
  LoadMoreLogEntry,
  AlertLogEntry,
  CloudEventLogEntry,
  ContainerEventLogEntry,
  DeployLogEntry,
  SkippedLogsEntry,
  RangeEdgeLogEntry,
  LastVisitLogEntry,
} from "@/models/LogEntry";
import { Container } from "@/models/Container";
import { useCloudAlerts, mergeAlerts, attachEvents, mergeCloudEvents, mergeDeploys, forgetPlaced } from "./cloudAlerts";
import { awaitingVerdict } from "@/models/ContainerUpdate";
import { useCloudConfig } from "./cloudConfig";
import { attachPatternMemory, fetchPatternContext, linesNeedingMemory } from "./patternMemory";

// Cloud aggregates events on a 15s window before an alert can even exist, so
// asking more often than that cannot surface anything sooner — it only costs
// requests. Polling on a timer also decouples the rate from log volume: this
// used to be driven by the buffer flush, which meant a chatty container hit
// Cloud roughly once a second, per open tab.
const ALERT_POLL_MS = 15_000;

/**
 * True for rows that came out of the log store, false for the ones the viewer
 * synthesises around them.
 *
 * Callers that need to anchor a range request on the edge of the list have to
 * skip the synthetic rows: an alert's id is its anchor timestamp in
 * nanoseconds, not a line hash, so handing it to the backend as `lastSeenId`
 * matches nothing and its date sits a millisecond off the line it followed.
 */
export function isStreamLog(entry: LogEntry<LogMessage>): boolean {
  return !(
    entry instanceof LoadMoreLogEntry ||
    entry instanceof AlertLogEntry ||
    entry instanceof CloudEventLogEntry ||
    entry instanceof ContainerEventLogEntry ||
    entry instanceof DeployLogEntry ||
    entry instanceof SkippedLogsEntry ||
    entry instanceof RangeEdgeLogEntry ||
    entry instanceof LastVisitLogEntry
  );
}

/**
 * useAlertMerger owns the Dozzle Cloud alert layer for one log view: the dedupe
 * state, the decoration of freshly loaded windows, and the poll that catches
 * alerts firing while the view is open.
 *
 * Shared between the live stream and the historical (jump-to-date) view. Both
 * assemble their windows differently but need identical alert behaviour, and
 * keeping this in one place is what stopped the historical view from silently
 * having none.
 */
export function useAlertMerger(
  messages: ShallowRef<LogEntry<LogMessage>[]>,
  containers: Ref<Container[]>,
  params: Ref<URLSearchParams>,
  anchor?: MaybeRefOrGetter<Date | undefined>,
) {
  const { fetchAlerts, available: alertsAvailable } = useCloudAlerts();
  // Error memory rides the same poll. Cloud finds the lines in the logs it was
  // streamed, so without the streamLogs opt-in there is nothing to ask.
  const { cloudConfig } = useCloudConfig();
  const memoryAvailable = computed(() => !!cloudConfig.value?.linked && !!cloudConfig.value?.streamLogs);
  // Alerts already placed, so overlapping scroll windows — and a merged view,
  // where cloud reports one incident once per container it touched — don't
  // draw the same incident twice.
  const placedAlerts = new Set<string>();
  // Newest log timestamp the poll has already asked Cloud about. Events only
  // describe lines, so a window that gained no lines cannot have gained
  // events — and skipping them keeps a quiet container's poll from carrying a
  // payload of up to a thousand rows the viewer would discard. Alerts are
  // still requested every time: an alert's anchor is older than the alert, so
  // one can land on a line that has been on screen for a while.
  let polledThrough: number | undefined;
  // Bumped on every stream change so a response that was already in flight
  // cannot merge into the window that replaced it.
  let generation = 0;
  // The viewer clears its messages when the stream changes (container switch,
  // filter change). Without this the seen-set would outlive the entries it was
  // tracking, and alerts already scrolled past would never render again.
  //
  // Watched by value, not by identity. Both of these are computed: `params` builds
  // a fresh URLSearchParams and a single-container view builds a fresh `[container]`
  // on every re-evaluation, so watching the refs themselves fired on every
  // containers-changed event — which on a busy host is constant. Each of those
  // wiped the dedupe state for a stream that had not changed at all, and the next
  // poll drew every alert on screen a second time.
  watch([() => params.value.toString(), () => containers.value.map((c) => c.id).join(",")], () => {
    placedAlerts.clear();
    polledThrough = undefined;
    generation++;
  });

  /**
   * Widens a window to cover the moment the view was opened on.
   *
   * A log-anchored alert is always inside the lines it triggered on, so a range
   * taken off those lines finds it. A metric or container alert has no line at
   * all — it is positioned by its timestamp alone — and the historical view
   * opens on exactly such a moment, which a quiet container can leave outside
   * the range of every line loaded around it. Asking about the anchor itself is
   * what makes "show me the logs around it" show the thing that sent you there.
   */
  function widenToAnchor(range: { from: number; to: number }) {
    const at = toValue(anchor)?.getTime();
    if (at === undefined || Number.isNaN(at)) return range;
    return { from: Math.min(range.from, at), to: Math.max(range.to, at) };
  }

  // The lines can be of containers the view no longer has: removed ones, read back from Cloud.
  const containerIDs = (logs: LogEntry<LogMessage>[]) => [
    ...new Set([...containers.value.map((c) => c.id), ...logs.map((l) => l.containerID).filter(Boolean)]),
  ];

  /**
   * Decorates a freshly loaded, time-sorted run of logs with any Dozzle Cloud
   * alerts that fired inside it.
   *
   * fetchAlerts never rejects, but the guard is kept regardless: this runs on
   * the scroll path, where the log lines have already been fetched. A cloud
   * problem must degrade to "no alerts", never cost the user their logs.
   *
   * stillWanted says whether the caller will still use the result once the fetch
   * returns. The merge records what it places, so merging for a result that gets
   * thrown away would mark rows as drawn that never were.
   */
  async function withAlerts(
    logs: LogEntry<LogMessage>[],
    stillWanted: () => boolean = () => true,
  ): Promise<LogEntry<LogMessage>[]> {
    if (!alertsAvailable.value || logs.length === 0) return logs;
    try {
      // Scanned rather than read off the ends: the historical view assembles
      // its opening window from two overlapping range queries, so the newest
      // line is not reliably the last one. Taking logs[last] there could close
      // the window early and drop every alert anchored past it.
      let earliest = logs[0].date.getTime();
      let latest = earliest;
      for (const l of logs) {
        const t = l.date.getTime();
        if (t < earliest) earliest = t;
        if (t > latest) latest = t;
      }
      const range = widenToAnchor({ from: earliest, to: latest + 1 });
      const { alerts, events } = await fetchAlerts(containerIDs(logs), new Date(range.from), new Date(range.to), {
        events: true,
      });
      if (!stillWanted()) return logs;
      attachEvents(logs, events);
      const { logs: withDeploys } = mergeDeploys(logs, events, placedAlerts);
      return mergeAlerts(mergeCloudEvents(withDeploys, events, placedAlerts), alerts, placedAlerts);
    } catch (err) {
      console.error(err);
      return logs;
    }
  }

  /**
   * Decorates the logs already on screen with any alerts that fired inside
   * them.
   *
   * Scrollback loads only run when the user scrolls, so without this an alert
   * that fired inside the window the viewer *opens* on never appeared — the
   * most common case there is, since "something just happened" is usually why
   * the container got opened at all.
   *
   * Safe to call repeatedly: placedAlerts dedupes, and an unchanged window
   * merges nothing.
   */
  async function decorateVisibleNow() {
    if (!alertsAvailable.value || containers.value.length === 0) return;

    // Load-more rows pin to the ends of the list and carry `now` as their date,
    // so they have to be held out of the merge — a time-anchored alert would
    // otherwise sort ahead of the head one and push it off the top, or past the
    // tail one in the historical view and strand it mid-list.
    const current = messages.value;
    let start = 0;
    let end = current.length;
    if (current[start] instanceof LoadMoreLogEntry) start++;
    if (end > start && current[end - 1] instanceof LoadMoreLogEntry) end--;
    const head = current.slice(0, start);
    const tail = current.slice(end);
    const logs = current.slice(start, end);
    if (logs.length === 0) return;

    try {
      // Same scan as withAlerts, for the same reason: the ends of the list are
      // not reliably the ends of its time range.
      let earliest = logs[0].date.getTime();
      let newest = earliest;
      for (const l of logs) {
        const t = l.date.getTime();
        if (t < earliest) earliest = t;
        if (t > newest) newest = t;
      }
      const range = widenToAnchor({ from: earliest, to: newest + 1 });
      const from = new Date(range.from);
      const to = new Date(range.to);
      // Origins only, like scrollback. An incident already running when this
      // window opens shows through the per-line badges instead, which is both
      // more precise and cheaper than a second block.
      // An update marker still waiting on its verdict asks too: the verdict
      // lands without a new line, and a quiet container would never see it.
      const wantEvents =
        polledThrough === undefined ||
        newest > polledThrough ||
        logs.some((l) => l instanceof DeployLogEntry && awaitingVerdict(l.date, l.verdict));
      const startedAt = generation;

      const memoryLines = memoryAvailable.value ? linesNeedingMemory(logs) : [];
      const [{ alerts, events }, memoryHits] = await Promise.all([
        fetchAlerts(containerIDs(logs), from, to, { events: wantEvents }),
        fetchPatternContext(memoryLines, from, to),
      ]);

      // The window can be replaced while the request is out — a container
      // switch, or a live flush appending lines. Writing the old merge back
      // would clobber it, so drop the response instead and let the next pass
      // ask for the window that is actually on screen. Checked before merging:
      // mergeAlerts records what it places in placedAlerts, so bailing after it
      // would mark these alerts as drawn when they never were.
      if (startedAt !== generation || messages.value !== current) return;
      polledThrough = newest;

      // Badges mutate the entries in place, so the list has to be reassigned
      // for Vue to see it — messages is a shallowRef.
      const badged = attachEvents(logs, events);
      const remembered = attachPatternMemory(logs, memoryHits);
      const { logs: withDeploys, changed: judged } = mergeDeploys(logs, events, placedAlerts);
      const withEvents = mergeCloudEvents(withDeploys, events, placedAlerts);
      const merged = mergeAlerts(withEvents, alerts, placedAlerts);
      if (!badged && !remembered && !judged && merged === logs) return;
      messages.value = [...head, ...merged, ...tail];
    } catch (err) {
      console.error(err);
    }
  }

  // The opening window is assembled without alerts — only scrollback fetches
  // them — and the frames that assemble it arrive as a burst describing the
  // same window, so callers get a debounced entry point rather than the raw one.
  const decorateVisible = useDebounceFn(decorateVisibleNow, 400);

  // An alert's anchor is the timestamp of the event that triggered it, which is
  // always older than the alert itself — so the poll re-asks the whole visible
  // window rather than only the slice since the last call. A window that only
  // moved forward would never see an alert land on a line already on screen.
  // This matters in the historical view too, where the window never moves at
  // all: triage can attach an alert to a line that scrolled past days ago.
  const visible = useDocumentVisibility();
  const alertPoll = useIntervalFn(
    () => {
      if (visible.value === "visible") decorateVisibleNow();
    },
    ALERT_POLL_MS,
    { immediate: false },
  );

  // Only runs when Cloud is actually linked. An unlinked Dozzle has no alerts
  // to fetch, so a timer there is pure waste — and an unconditional interval
  // also hangs any test that drains pending timers.
  //
  // The immediate pass on becoming linked matters twice. The cloud config is
  // fetched asynchronously at boot, so on an ordinary load this flips true
  // *after* the view has already assembled its first window — without it the
  // opening window would sit bare until the first tick. It also covers linking
  // mid-session: alerts start appearing at once rather than up to a poll later.
  watch(
    alertsAvailable,
    (linked) => {
      if (!linked) {
        alertPoll.pause();
        return;
      }
      alertPoll.resume();
      decorateVisible();
    },
    { immediate: true },
  );

  return {
    withAlerts,
    decorateVisible,
    alertsAvailable,
    // For a view that trims its window, with the rows the trim removed.
    forgetTrimmed: (rows: LogEntry<LogMessage>[]) => forgetPlaced(rows, placedAlerts),
  };
}
