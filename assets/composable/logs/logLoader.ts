import { ShallowRef, type Ref } from "vue";
import { type LogMessage, DeployLogEntry, LogEntry, LoadMoreLogEntry, SkippedLogsEntry } from "@/models/LogEntry";
import { Container, isStopped } from "@/models/Container";
import type { PastPage } from "@/composable/containers/pastContainers";
import { loadBetween } from "./loadBetween";
import { notOnScreen } from "./logWindow";
import { useAlertMerger, isStreamLog } from "@/composable/cloud/alertMerger";

// Matches the rolling window size used for stats history
const LOG_WINDOW_FOR_DELTA = 300;

// What one windowed fetch returns at most when it is not asked for a minimum
// (defaultFetchSize in internal/web/logs_fetch.go). Fewer means the window held
// no more than that.
export const FETCH_PAGE = 500;

/**
 * Where loading older lines continues from: the latest, across the containers that
 * have not reached their start, of each one's oldest line on screen. Below it every
 * container's lines are on screen. A container with no line on screen says nothing
 * about where that is, so it does not count.
 */
export function olderCursor(
  oldestByContainer: Map<string, LogEntry<LogMessage>>,
  reachedStart: Set<string>,
): LogEntry<LogMessage> | undefined {
  let cursor: LogEntry<LogMessage> | undefined;
  for (const [id, oldest] of oldestByContainer) {
    if (reachedStart.has(id)) continue;
    if (!cursor || oldest.date > cursor.date) cursor = oldest;
  }
  return cursor;
}

/**
 * Merges older lines, sorted by time, into the window by time. A line older than
 * the cursor can still belong between lines already on screen, from a container
 * whose own oldest line is older still, so the lines cannot just be prepended.
 */
export function mergeByTime(messages: LogEntry<LogMessage>[], lines: LogEntry<LogMessage>[]): LogEntry<LogMessage>[] {
  if (lines.length === 0) return messages;
  const merged: LogEntry<LogMessage>[] = [];
  let i = 0;
  for (const m of messages) {
    const at = m.date.getTime();
    while (i < lines.length && lines[i].date.getTime() <= at) merged.push(lines[i++]);
    merged.push(m);
  }
  while (i < lines.length) merged.push(lines[i++]);
  return merged;
}

/** The containers that sent fewer lines than asked for, so the window widened back to their start. */
export function reachedStartIn(containers: Container[], logs: LogEntry<LogMessage>[], asked: number): Set<string> {
  const counts = new Map<string, number>();
  for (const l of logs) counts.set(l.containerID, (counts.get(l.containerID) ?? 0) + 1);
  return new Set(containers.filter((c) => (counts.get(c.id) ?? 0) < asked).map((c) => c.id));
}

export function useLogLoader(
  messages: ShallowRef<LogEntry<LogMessage>[]>,
  containers: Ref<Container[]>,
  params: Ref<URLSearchParams>,
  loadingMore: Ref<boolean | "cloud">,
  {
    floor,
    startEdge,
    loadedOlder,
    markersTrimmed,
    anchor,
    readPast,
    opening,
  }: {
    // The start the person picked; nothing older is loaded.
    floor?: Ref<Date | undefined>;
    // The row that replaces the loader once the floor is reached.
    startEdge?: () => LogEntry<LogMessage>;
    // Called after each load of older lines, with the containers whose every line
    // back to their start (or the floor) is now on screen.
    loadedOlder?: (reachedStart: Set<string>) => void;
    // Called with the update markers a trim took off the window.
    markersTrimmed?: (markers: DeployLogEntry[]) => void;
    // The moment the view was opened on, which an alert can sit on without a line.
    anchor?: () => Date | undefined;
    // Starts reading what came before every container here, one page a call.
    readPast?: (row: LoadMoreLogEntry) => () => Promise<PastPage>;
    // Resolves once nothing is cut off the top of a log that is still opening.
    opening?: (row: LoadMoreLogEntry) => Promise<void>;
  } = {},
) {
  const { withAlerts, decorateVisible, forgetTrimmed } = useAlertMerger(messages, containers, params, anchor);

  // Every trim goes through here. Scrolling back reloads those lines, and their
  // decorations have to come with them.
  function windowTrimmed(removed: LogEntry<LogMessage>[]) {
    forgetTrimmed(removed);
    markersTrimmed?.(removed.filter((m) => m instanceof DeployLogEntry));
  }

  // The containers whose start is on screen, for each window. A fresh window
  // (another view, filter or stream) opens under a new load-more row.
  const reachedStartByLoader = new WeakMap<LoadMoreLogEntry, Set<string>>();

  function wholeFrom(entry: LoadMoreLogEntry) {
    const ids = new Set(containers.value.map((c) => c.id));
    const oldest = new Map<string, LogEntry<LogMessage>>();
    for (const log of messages.value) {
      if (oldest.size === ids.size) break;
      if (ids.has(log.containerID) && !oldest.has(log.containerID) && isStreamLog(log))
        oldest.set(log.containerID, log);
    }
    return olderCursor(oldest, reachedStartByLoader.get(entry) ?? new Set())?.id;
  }
  watch(
    () => messages.value[0],
    (first) => first instanceof LoadMoreLogEntry && (first.wholeFrom = () => wholeFrom(first)),
    { immediate: true },
  );

  // Loads overlap, like scrolling up while a skipped run expands, so the
  // indicator stays on until the last one finishes.
  let inFlight = 0;
  function started(from: true | "cloud" = true) {
    inFlight++;
    loadingMore.value = from;
  }
  function finished() {
    if (--inFlight === 0) loadingMore.value = false;
  }

  // Resolves true when the load brought lines, or "start" when it only found a
  // container's start, so another one from the row still on screen can get further.
  async function loadOlderLogs(entry: LoadMoreLogEntry): Promise<boolean | "start"> {
    if (!(messages.value[0] instanceof LoadMoreLogEntry)) throw new Error("No loadMoreLogEntry on first item");
    if (containers.value.length === 0) return false;
    if (opening) {
      await opening(entry);
      if (messages.value[0] !== entry) return false;
    }

    const [loader, ...existingLogs] = messages.value;

    let reachedStart = reachedStartByLoader.get(entry);
    if (!reachedStart) reachedStartByLoader.set(entry, (reachedStart = new Set()));
    // Containers already at their start would only send back what is on screen.
    const pending = containers.value.filter((c) => !reachedStart.has(c.id));
    // shortcut: a removed copy's lines come after every living copy's, however far back those go;
    // read Cloud from where the removed one ended if that hides too much in apps with several copies.
    if (pending.length === 0) return loadPast(entry);

    const containerIDs = new Set(containers.value.map((c) => c.id));
    const oldestByContainer = new Map<string, LogEntry<LogMessage>>();
    const countByContainer = new Map<string, number>();
    const nthByContainer = new Map<string, LogEntry<LogMessage>>();
    for (const log of existingLogs) {
      const id = log.containerID;
      // Rows that are not lines, like an update marker dated when its container
      // started, say nothing about how far back the lines on screen go.
      if (!id || !containerIDs.has(id) || !isStreamLog(log)) continue;
      if (!oldestByContainer.has(id)) {
        oldestByContainer.set(id, log);
      }
      const count = (countByContainer.get(id) ?? 0) + 1;
      countByContainer.set(id, count);
      if (count <= LOG_WINDOW_FOR_DELTA) {
        nthByContainer.set(id, log);
      }
    }

    const cursor = olderCursor(oldestByContainer, reachedStart);
    let to = cursor?.date ?? (existingLogs.find(isStreamLog) ?? existingLogs[0] ?? loader).date;

    // With a floor, every load asks for [floor, cursor] at once. Docker scans its
    // log from the start for any window, so a narrower one costs the same and could
    // come back empty above lines that exist, while a `min` would widen the window
    // past the floor.
    const start = floor?.value;
    let from = start;
    if (!from) {
      const nth = cursor && nthByContainer.get(cursor.containerID);
      const delta = to.getTime() - (nth?.date ?? to).getTime();
      from = new Date(to.getTime() + (delta !== 0 ? delta : -60_000));
    }

    // Without a floor, a container whose oldest line on screen is older than `from`
    // already has every line in [from, to] on screen, and `min` would only widen its
    // window to send back more of them. With a floor it stays, so it can reach it.
    const since = from;
    let fetching = start ? pending : pending.filter((c) => !((oldestByContainer.get(c.id)?.date ?? since) < since));
    // One the stream leaves out, a replaced swarm task, can have run on after the cursor: its last lines
    // go between those on screen, so it is read from its end first.
    const outlived = pending.filter(
      (c) => !start && cursor && isStopped(c) && !oldestByContainer.has(c.id) && c.finishedAt > cursor.date,
    );
    if (outlived.length > 0) {
      fetching = outlived;
      to = new Date();
    }
    // Split across the containers asked, so a page stays about 100 lines as
    // containers reach their start. With many, one line each would mostly be lines already on screen.
    const min = start ? undefined : Math.max(5, Math.ceil(100 / fetching.length));

    // Asked again after a failure.
    if (loader.past === "failed") loader.past = undefined;
    try {
      started();
      // lastSeenId pins the cursor's own container to the line on screen, and
      // widens `to` a little, which only brings back lines already on screen.
      const { logs, signal } = await loadBetween(fetching, params, from, to, {
        min,
        lastSeenId: outlived.length > 0 ? undefined : cursor?.id,
      });
      // The stream keeps flushing while the page loads, and a fresh window opens
      // under a new loader, so merge into what is on screen now, not the snapshot.
      if (signal.aborted || messages.value[0] !== loader) return false;

      const reachedBefore = reachedStart.size;
      for (const id of reachedStartIn(fetching, logs, min ?? FETCH_PAGE)) reachedStart.add(id);
      const reachedFloor = start !== undefined && containers.value.every((c) => reachedStart.has(c.id));
      const head = reachedFloor && startEdge ? startEdge() : loader;
      const older = await withAlerts(logs.filter(notOnScreen(messages.value)), () => messages.value[0] === loader);
      await entry.whenStill?.();
      const current = messages.value;
      if (current[0] !== loader) return false;
      if (older.length > 0 || head !== loader) {
        entry.beforeInsert?.();
        messages.value = [head, ...mergeByTime(current.slice(1), older)];
      }
      loadedOlder?.(new Set(reachedStart));
      return older.length > 0 || (reachedStart.size > reachedBefore && "start");
    } catch (err) {
      console.error(err);
      loader.past = "failed";
      return false;
    } finally {
      finished();
    }
  }

  // Like the starts reached, a place in the past belongs to one window.
  const pastByLoader = new WeakMap<LoadMoreLogEntry, NonNullable<ReturnType<NonNullable<typeof readPast>>>>();

  async function loadPast(loader: LoadMoreLogEntry): Promise<boolean | "start"> {
    if (!readPast) return false;
    let next = pastByLoader.get(loader);
    if (!next) pastByLoader.set(loader, (next = readPast(loader)));
    // Asked again after a failure or a stop.
    if (loader.past === "failed" || loader.past === "stopped") loader.past = "cloud";
    try {
      started(loader.past === "cloud" ? "cloud" : true);
      const { lines, more, stopped } = await next();
      const older = await withAlerts(lines.filter(notOnScreen(messages.value)), () => messages.value[0] === loader);
      await loader.whenStill?.();
      const current = messages.value;
      if (current[0] !== loader) return false;
      if (older.length > 0) {
        loader.beforeInsert?.();
        messages.value = [loader, ...mergeByTime(current.slice(1), older)];
      }
      if (stopped) loader.past = "stopped";
      return older.length > 0 || (more && "start");
    } catch (err) {
      console.error(err);
      if (loader.past === "cloud") loader.past = "failed";
      return false;
    } finally {
      finished();
    }
  }

  async function loadSkippedLogs(entry: SkippedLogsEntry) {
    if (containers.value.length === 0) return;

    const from = entry.firstSkipped.date;
    const to = entry.lastSkippedLog.date;

    try {
      started();
      const { logs, signal } = await loadBetween(containers.value, params, from, to, {
        lastSeenId: entry.lastSkippedLog.id,
      });
      if (signal.aborted) return;
      // lastSeenId widens `to` for every container, past the skipped run, and the
      // server stops before the line it names, so the run's last line is the entry's.
      const run: LogEntry<LogMessage>[] = logs.filter((l) => l.date <= to);
      if (notOnScreen(run)(entry.lastSkippedLog)) run.push(entry.lastSkippedLog);
      const skipped = run.filter(notOnScreen(messages.value));

      if (skipped.length > 0) {
        const withAlertsApplied = await withAlerts(skipped, () => messages.value.includes(entry));
        // A fresh window or a trim may have dropped the entry while alerts loaded.
        if (!messages.value.includes(entry)) return;
        const updated = messages.value.flatMap((log) => (log === entry ? withAlertsApplied : [log]));
        // Trimming takes the load-more row off the top. A new entry, as in flushNow: the
        // old one may remember a start that is no longer on screen.
        if (updated.length > config.maxLogs) {
          windowTrimmed(updated.slice(0, -config.maxLogs));
          messages.value = [new LoadMoreLogEntry(new Date(), loadOlderLogs), ...updated.slice(-config.maxLogs)];
        } else {
          messages.value = updated;
        }
      }
    } catch (err) {
      console.error(err);
    } finally {
      finished();
    }
  }

  return { loadOlderLogs, loadSkippedLogs, withAlerts, decorateWithAlerts: decorateVisible, windowTrimmed };
}
