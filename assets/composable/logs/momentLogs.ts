import type { ShallowRef } from "vue";
import type { Container } from "@/models/Container";
import { type LogEntry, type LogMessage, LoadMoreLogEntry } from "@/models/LogEntry";
import { loadBetween } from "./loadBetween";
import type { pastLog, PastPage } from "@/composable/containers/pastContainers";
import { FETCH_PAGE, mergeByTime, reachedStartIn } from "./logLoader";
import { notOnScreen } from "./logWindow";

// Asked for past now: the host's clock can be ahead of the browser's.
const AHEAD_MS = 24 * 60 * 60_000;

// Lines a page holds, split across the containers it is read from.
const PAGE = 100;

// Reads in a row that a filter may leave empty before the reader is asked whether to go on.
const MAX_EMPTY = 5;

type MomentOptions = {
  at: Date;
  messages: ShallowRef<LogEntry<LogMessage>[]>;
  containers: Ref<Container[]>;
  params: Ref<URLSearchParams>;
  loadingMore: Ref<boolean | "cloud">;
  loadOlderLogs: (entry: LoadMoreLogEntry) => Promise<boolean | "start">;
  withAlerts: (logs: LogEntry<LogMessage>[]) => Promise<LogEntry<LogMessage>[]>;
  /**
   * The view holds every line up to now. The stream takes over from `since`, and replays
   * only so many lines, so it has to open before anything else is waited for.
   */
  goLive: (since?: Date) => void;
  /** The containers the app has replaced: their lines from a moment on, and the ones before the moment opened on. */
  past?: { onFrom: ReturnType<typeof pastLog>["onFrom"]; older: () => Promise<PastPage> };
  /** Nothing goes back to the moment: the oldest line there is comes after it. */
  startsLater?: (oldest: Date) => void;
  /** Opens the moment again, after a read that failed. */
  reopen: () => void;
};

/**
 * A log opened on a moment in the past: the lines around it, older ones above on
 * scroll as in the live view, newer ones below a page at a time until they reach now.
 */
export function useMomentLogs(options: MomentOptions) {
  const {
    at,
    messages,
    containers,
    params,
    loadingMore,
    loadOlderLogs,
    withAlerts,
    goLive,
    past,
    startsLater,
    reopen,
  } = options;
  // Every line up to here is on screen.
  let readTo = at;
  // Bumped by each open and on the way out, so a page still loading is dropped.
  let turn = 0;
  const leaving = new AbortController();
  onScopeDispose(() => {
    turn++;
    leaving.abort();
  });

  // Opening, Dozzle Cloud can fail on the lines before the moment, or on the ones from it on.
  let failed = { before: false, after: false };
  const unlessDown = async <T>(side: keyof typeof failed, page?: Promise<T>) => {
    const mine = failed;
    try {
      return await page;
    } catch (e) {
      console.warn(e);
      mine[side] = true;
      return undefined;
    }
  };

  function failedRow() {
    const row = new LoadMoreLogEntry(new Date(), async () => reopen());
    row.past = "failed";
    return row;
  }

  // Each container sends its own page, and a full one may have more after it. Lines past
  // the earliest such end wait for the next page, or they would show above ones not read yet.
  async function readForward(opening = false) {
    const mine = turn;
    let empty = 0;
    let asked = Math.max(20, Math.ceil(PAGE / containers.value.length));
    while (true) {
      const from = readTo;
      const [{ logs: here, signal }, gone] = await Promise.all([
        loadBetween(containers.value, params, from, new Date(Date.now() + AHEAD_MS), {
          maxStart: asked,
          leaving: leaving.signal,
        }),
        opening ? unlessDown("after", past?.onFrom(from)) : past?.onFrom(from),
      ]);
      if (signal.aborted || mine !== turn) return undefined;
      if (opening && failed.after) return { lines: [], from, reachedNow: false, stopped: false };
      const logs = gone?.lines.length ? mergeByTime(gone.lines, here) : here;
      const pages = Map.groupBy(here, (line) => line.containerID);
      const ends = [...pages.values()].filter((p) => p.length >= asked).map((p) => p.at(-1)!.date.getTime());
      if (gone?.end !== undefined) ends.push(gone.end);
      const reachedNow = ends.length === 0;
      const end = Math.min(...ends);
      const lines = logs.filter((l) => reachedNow || l.date.getTime() <= end).filter(notOnScreen(messages.value));
      const none = !reachedNow && lines.length === 0;
      if (none && asked < FETCH_PAGE && end !== gone?.end) {
        asked = FETCH_PAGE;
        continue;
      }
      // shortcut: past 500 lines of one container in one millisecond, the rest of that
      // millisecond is skipped. Page by line id if that ever shows up.
      if (!reachedNow) readTo = new Date(lines.length > 0 || end > from.getTime() ? end : end + 1);
      // The row at the bottom loads again only when lines came in, so an empty read has to go on here.
      if (none && ++empty < MAX_EMPTY) continue;
      return { lines, from, reachedNow, stopped: none };
    }
  }

  async function open() {
    const opened = ++turn;
    readTo = at;
    failed = { before: false, after: false };
    loadingMore.value = true;
    try {
      const min = Math.max(1, Math.ceil(PAGE / containers.value.length));
      const readBack = async () => {
        const { logs, signal } = await loadBetween(containers.value, params, new Date(at.getTime() - 5 * 60_000), at, {
          min,
          leaving: leaving.signal,
        });
        if (signal.aborted || opened !== turn) return undefined;
        // With every line still here above it on screen, what came before is in the containers that are gone.
        const atStart = reachedStartIn(containers.value, logs, min).size === containers.value.length;
        return atStart && past ? mergeByTime((await unlessDown("before", past.older()))?.lines ?? [], logs) : logs;
      };
      const [before, newer] = await Promise.all([readBack(), readForward(true)]);
      if (opened !== turn || !before || !newer) return;
      const merged = mergeByTime(before, newer.lines.filter(notOnScreen(before)));
      if (before.length === 0 && merged.length > 0 && !failed.before) startsLater?.(merged[0].date);
      const lines = newer.reachedNow ? merged : await withAlerts(merged);
      if (opened !== turn) return;
      if (lines.length === 0 && (failed.before || failed.after)) {
        messages.value = [failedRow()];
        return;
      }
      if (lines.length === 0 && newer.reachedNow) return goLive();
      // A row's id is its date and its key, so the two loaders are a millisecond apart.
      const now = Date.now();
      const top = new LoadMoreLogEntry(new Date(now), loadOlderLogs);
      const bottom = newer.reachedNow ? [] : [new LoadMoreLogEntry(new Date(now + 1), loadNewerLogs, false)];
      if (failed.before) top.past = "failed";
      // The log stops at the moment then, rather than pass lines from another time off as it.
      if (failed.after) bottom[0].past = "failed";
      if (newer.stopped) bottom[0].past = "stopped";
      messages.value = [top, ...lines, ...bottom];
      if (newer.reachedNow) goLive(newer.from);
    } catch (error) {
      if (opened !== turn) return;
      console.error(error);
      messages.value = [failedRow()];
    } finally {
      if (opened === turn) loadingMore.value = false;
    }
  }

  // Resolves true when lines came in, so the row, if still on screen, loads again.
  async function loadNewerLogs(entry: LoadMoreLogEntry): Promise<boolean> {
    const opened = turn;
    entry.past = undefined;
    loadingMore.value = true;
    try {
      const newer = await readForward();
      if (!newer) return false;
      const lines = newer.reachedNow ? newer.lines : await withAlerts(newer.lines);
      if (opened !== turn || messages.value.at(-1) !== entry) return false;
      // mergeByTime puts its second list first within a millisecond, and these go on from what is shown.
      // By time, not just below: a removed container's lines above can be newer than these.
      const above = messages.value.slice(0, -1);
      const top = above[0] instanceof LoadMoreLogEntry ? above.splice(0, 1) : [];
      messages.value = [...top, ...mergeByTime(lines, above), ...(newer.reachedNow ? [] : [entry])];
      if (newer.reachedNow) goLive(newer.from);
      if (newer.stopped) entry.past = "stopped";
      return !newer.reachedNow && !newer.stopped;
    } catch (error) {
      if (opened !== turn) return false;
      console.error(error);
      entry.past = "failed";
      return false;
    } finally {
      if (opened === turn) loadingMore.value = false;
    }
  }

  return { open };
}
