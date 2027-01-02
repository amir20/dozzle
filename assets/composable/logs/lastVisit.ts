import {
  LastVisitLogEntry,
  LoadMoreLogEntry,
  type LogEntry,
  type LogMessage,
  RangeEdgeLogEntry,
  SkippedLogsEntry,
} from "@/models/LogEntry";
import type { App } from "@/models/appKey";
import { isStreamLog } from "@/composable/cloud/alertMerger";
import { dayBucket } from "@/utils/date";
import { appPageKey } from "./appPage";
import { momentOf } from "./timeRange";

type Visit = {
  /** The newest line that was on screen. */
  line: number;
  /** Everything written up to then was seen: when the reader left, or their last line if they had scrolled up. */
  since: number;
  /** When the reader left. */
  left: number;
};

const MAX_APPS = 100;
// Away for less than this is still the same visit.
const BREAK_MS = 60 * 60_000;

// Of this browser only, and outside any component, so a page on its way out can still write to it.
const visits = useStorage<Record<string, Visit>>("DOZZLE_LAST_VISITS", {});

/** Saves a visit, and drops the apps visited longest ago. */
export function rememberVisit(all: Record<string, Visit>, key: string, visit: Visit): Record<string, Visit> {
  const entries = Object.entries({ ...all, [key]: visit }).sort(([, a], [, b]) => b.left - a.left);
  return Object.fromEntries(entries.slice(0, MAX_APPS));
}

export type LastVisit = ReturnType<typeof useLastVisit>;

/** The visit before this one, and what came after it. Kept while the page is opened on one moment after another. */
export function useLastVisit(app: Ref<App>) {
  const { key } = app.value;
  // With the time this visit began: lines that come later are read as they arrive.
  const last = shallowRef<Visit & { opened: number }>();
  const hasNew = ref(false);
  /** How many lines are new. Undefined until all of them have been loaded. */
  const count = ref<number>();
  /** When the line under the marker was written. Undefined while the place is above the loaded lines. */
  const place = ref<number>();

  function begin() {
    const before = visits.value[key];
    const opened = Date.now();
    last.value = before && opened - before.left >= BREAK_MS ? { ...before, opened } : undefined;
    hasNew.value = false;
    count.value = undefined;
  }
  begin();
  // Coming back to a tab left open is another visit too.
  watch(useDocumentVisibility(), (tab) => {
    if (tab === "visible" && Date.now() - (visits.value[key]?.left ?? Infinity) >= BREAK_MS) begin();
  });

  const ids = computed(() => app.value.all.map((c) => c.id));
  return { key, ids, last, hasNew, count, place };
}

const timeOf = (m: LogEntry<LogMessage>) => (m instanceof SkippedLogsEntry ? m.firstSkipped.date : m.date).getTime();

/**
 * Puts the marker above the first line written after `line`. Without an older line above it there
 * can be more new ones still to load, unless the log was opened right there (`openedThere`).
 */
export function markLastVisit(
  messages: LogEntry<LogMessage>[],
  { line, since, opened }: Pick<Visit, "line" | "since"> & { opened: number },
  openedThere = false,
): LogEntry<LogMessage>[] {
  let i = messages.findIndex((m) => (isStreamLog(m) || m instanceof SkippedLogsEntry) && timeOf(m) > line);
  if (i === -1 || timeOf(messages[i]) > opened) return messages;
  if (!openedThere && !messages.slice(0, i).some(isStreamLog)) return messages;
  // A row that says a container was replaced or updated belongs to the line below it.
  const belongs = (m: LogEntry<LogMessage>) =>
    !isStreamLog(m) && !(m instanceof LoadMoreLogEntry || m instanceof RangeEdgeLogEntry) && timeOf(m) > line;
  while (i > 0 && belongs(messages[i - 1])) i--;
  return [
    ...messages.slice(0, i),
    new LastVisitLogEntry(new Date(since), new Date(timeOf(messages[i]))),
    ...messages.slice(i),
  ];
}

/**
 * The lines written between the last visit and this one. Undefined when some may be missing:
 * only a line from before the last visit says that a container's newer ones are all loaded.
 */
export function countNew(
  messages: LogEntry<LogMessage>[],
  ids: string[],
  { line, opened }: Pick<Visit, "line"> & { opened: number },
): number | undefined {
  if (messages.some((m) => m instanceof SkippedLogsEntry)) return undefined;
  const lines = messages.filter(isStreamLog);
  const reached = new Set(lines.filter((m) => timeOf(m) <= line).map((m) => m.containerID));
  if (!ids.every((id) => reached.has(id))) return undefined;
  return lines.filter((m) => timeOf(m) > line && timeOf(m) <= opened).length;
}

/** Marks where the last visit to an app's page ended, and remembers how far this one gets. */
export function useLastVisitMarker(messages: Ref<LogEntry<LogMessage>[]>): Ref<LogEntry<LogMessage>[]> {
  const page = inject(appPageKey, undefined);
  const visit = page?.visit;
  if (!visit) return messages;

  const { paused, visible } = useScrollContext();
  const { caughtUp, levels, streamConfig, timeRange } = useLoggingContext();
  const { isSearching } = useSearchFilter();
  const tab = useDocumentVisibility();
  // A narrowed log says nothing about the lines it leaves out.
  const whole = computed(
    () =>
      !isSearching.value &&
      levels.value.size === allLevels.length &&
      streamConfig.value.stdout &&
      streamConfig.value.stderr &&
      page.hiddenIds.value.size === 0,
  );
  const following = () => !paused.value && caughtUp.value;

  let line = 0;
  let since = 0;
  watch(visible, (shown) => {
    if (!shown || !whole.value || tab.value !== "visible") return;
    const newest = messages.value.findLast((m) => isStreamLog(m) && m.date <= shown.to);
    line = Math.max(line, newest?.date.getTime() ?? 0);
    since = following() ? Date.now() : Math.max(since, line);
  });

  function leave() {
    const before = visits.value[visit!.key];
    const left = Date.now();
    const seen = {
      line: Math.max(line, before?.line ?? 0),
      since: line && whole.value && following() ? left : Math.max(since, before?.since ?? 0),
      left,
    };
    if (seen.line) visits.value = rememberVisit(visits.value, visit!.key, seen);
  }
  // The last thing a page that is closed hears about.
  watch(tab, (now) => now === "hidden" && leave());
  onScopeDispose(() => tab.value === "visible" && leave());

  const marked = computed(() => {
    const { last } = visit;
    if (!last.value) return messages.value;
    const openedThere = momentOf(timeRange.value)?.getTime() === last.value.line;
    return markLastVisit(messages.value, last.value, openedThere);
  });
  watchEffect(() => {
    const last = visit.last.value;
    if (!last) return;
    visit.place.value = marked.value.find((m) => m instanceof LastVisitLogEntry)?.date.getTime();
    if (messages.value.some((m) => isStreamLog(m) && timeOf(m) > last.line && timeOf(m) <= last.opened))
      visit.hasNew.value = true;
    // Once known it stays, also when a busy log drops those lines again.
    if (whole.value && caughtUp.value)
      visit.count.value = countNew(messages.value, visit.ids.value, last) ?? visit.count.value;
  });
  return marked;
}

const DAY_MS = 24 * 60 * 60_000;

/** When the last visit was: "6:12 PM", "yesterday 6:12 PM", "Dec 24, 6:12 PM". `short` leaves out yesterday within a day. */
export function useVisitTime(date: MaybeRefOrGetter<Date>, short = false) {
  const clock = useMetricsClock({ hour: "numeric", minute: "2-digit" });
  const clockWithDay = useMetricsClock({ month: "short", day: "numeric", hour: "numeric", minute: "2-digit" });
  return computed(() => {
    const at = toValue(date);
    const day = dayBucket(at, undefined)?.key;
    if (day === 0 || (short && Date.now() - at.getTime() < DAY_MS)) return clock.value.format(at);
    if (day !== -1) return clockWithDay.value.format(at);
    const yesterday = new Intl.RelativeTimeFormat(locale.value || undefined, { numeric: "auto" }).format(-1, "day");
    return `${yesterday} ${clock.value.format(at)}`;
  });
}
