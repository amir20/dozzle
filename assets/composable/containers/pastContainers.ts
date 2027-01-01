import type { App } from "@/models/appKey";
import type { RemovedContainer } from "@/types/generated/container";
import type { LogEntry, LogMessage } from "@/models/LogEntry";
import { baseContainerName } from "@/composable/containers/baseContainerName";
import { mergeRemoved } from "@/composable/containers/removedHistory";
import { useCloudSearchHandoff } from "@/composable/cloud/cloudLogSearch";
import { cursorAt, fetchStoredLines, storedLine } from "@/composable/cloud/removedContainerLogs";

/** When the container last ran. Undefined when nothing saw it end: Cloud then only knows when it last heard of it. */
export function endedAt(r: RemovedContainer): number | undefined {
  if (r.fromCloud) return undefined;
  const finished = new Date(r.finishedAt);
  return (finished.getFullYear() > 1 ? finished : new Date(r.removedAt)).getTime();
}

/** Tells the removed containers that ran `app` before. */
function ranFor({ key, all }: Pick<App, "key" | "all">) {
  const names = new Set(all.map((c) => c.name));
  // A Swarm service moves between hosts. Anywhere else the same name on another host is another app.
  const host = key.startsWith("swarm/") ? undefined : all[0]?.host;
  return (r: RemovedContainer) => (!host || r.host === host) && names.has(baseContainerName(r.name));
}

/** The apps one log is made of, each with the removed containers that ran it. */
export const partsOf = (app: App, past: RemovedContainer[]) =>
  app.group ? app.group.apps.map((a) => ({ app: a, past: past.filter(ranFor(a)) })) : [{ app, past }];

// More names than this are one question to Cloud, about every container removed lately, instead of one each.
const MAX_NAMES = 10;

/**
 * The removed containers that ran the app before, newest first: the ones this Dozzle saw
 * go, and with `load` the ones Dozzle Cloud remembers.
 */
export function usePastContainers(app: Ref<Pick<App, "key" | "all" | "group">>) {
  const store = useContainerStore();
  const { removedContainers, cloudRemoved } = storeToRefs(store);
  const { available } = useCloudSearchHandoff();
  const names = computed(() => new Set(app.value.all.map((c) => c.name)));

  const past = computed(() => {
    const present = new Set(app.value.all.filter((c) => c.state !== "deleted").map((c) => c.id));
    const { group } = app.value;
    const ran = (group?.apps ?? [app.value]).map(ranFor);
    return mergeRemoved(removedContainers.value, [...cloudRemoved.value.values()]).filter(
      (r) => !present.has(r.id) && (!group?.hosts || group.hosts.has(r.host)) && ran.some((by) => by(r)),
    );
  });

  async function load() {
    if (!available.value) return;
    // shortcut: that one question stops at the 500 removed last. Ask Cloud by host or stack if a log needs older ones.
    await Promise.all((names.value.size > MAX_NAMES ? [""] : [...names.value]).map(store.askRemoved));
  }

  return { past, load };
}

// Lines one read aims for, and the most pages it asks for them.
const ENOUGH = 50;
const MAX_PAGES = 5;
// A filter that matches nothing stops here instead of reading all Cloud has. The next call reads on.
const MAX_HIDDEN = 5000;
// Cloud's own cap on containers read as one log.
const MAX_CONTAINERS = 200;
// Past that cap, how many containers beyond the time being read are asked for as well.
// shortcut: more copies than this running at once lose some lines there. Ask Cloud by app name if that shows up.
const MARGIN = 50;

/** When a removed container was last heard of, for the order they are read in. */
const lastHeard = (r: RemovedContainer) => endedAt(r) ?? new Date(r.removedAt).getTime();

/** `stopped` when it gave up on a filter that matches nothing, with more to read. */
export type PastPage = { lines: LogEntry<LogMessage>[]; more: boolean; stopped?: boolean };

/** The lines Dozzle Cloud kept of removed containers, all of them as one log. Lines `keep` turns down are read past. */
export function pastLog(
  list: () => Promise<RemovedContainer[]>,
  keep: (line: LogEntry<LogMessage>) => boolean = () => true,
) {
  /** The containers to ask for lines before `ms`. Lines from `floor` back need the next ones. */
  async function endingBefore(ms = Infinity) {
    const all = await list();
    if (all.length <= MAX_CONTAINERS) return { ids: all.map((r) => r.id) };
    const newestFirst = all.toSorted((a, b) => lastHeard(b) - lastHeard(a));
    const first = newestFirst.findIndex((r) => lastHeard(r) <= ms);
    const start = Math.max(0, (first === -1 ? all.length : first) - MARGIN);
    const next = newestFirst[start + MAX_CONTAINERS];
    return {
      ids: newestFirst.slice(start, start + MAX_CONTAINERS).map((r) => r.id),
      floor: next && lastHeard(next),
    };
  }

  /** The containers to ask for lines from `ms` on. Lines past `ceiling` need the next ones. */
  async function runningFrom(ms: number) {
    const all = (await list()).filter((r) => (endedAt(r) ?? Infinity) >= ms);
    if (all.length <= MAX_CONTAINERS) return { ids: all.map((r) => r.id) };
    const oldestFirst = all.toSorted((a, b) => lastHeard(a) - lastHeard(b));
    const first = oldestFirst.findIndex((r) => lastHeard(r) >= ms);
    const start = Math.max(0, (first === -1 ? all.length : first) - MARGIN);
    const window = oldestFirst.slice(start, start + MAX_CONTAINERS);
    const newerLeft = start + MAX_CONTAINERS < all.length;
    // The next ones can have started before the last of these ended.
    return { ids: window.map((r) => r.id), ceiling: newerLeft ? lastHeard(window.at(-MARGIN)!) : undefined };
  }

  /** Reads back a page a call, from the newest line or from `at`. */
  function backFrom(at?: Date) {
    let before = at && cursorAt(at.getTime());
    let hidden = 0;
    return async function next(): Promise<PastPage> {
      const lines: LogEntry<LogMessage>[] = [];
      let cursor = before;
      let more = true;
      let read = 0;
      for (let page = 0; more && page < MAX_PAGES && lines.length < ENOUGH; page++) {
        const { ids, floor } = await endingBefore(cursor ? Number(BigInt(cursor) / 1_000_000n) : undefined);
        if (ids.length === 0) {
          more = false;
          break;
        }
        const { hits = [], hasMore, nextBefore } = await fetchStoredLines(ids, { before: cursor });
        const all = hits.map(storedLine);
        const inReach = floor === undefined ? all : all.filter((l) => l.date.getTime() > floor);
        lines.push(...inReach.filter(keep));
        read += inReach.length;
        more = !!hasMore && !!nextBefore;
        cursor = nextBefore;
        if (floor !== undefined && (!more || inReach.length < all.length)) {
          more = true;
          cursor = cursorAt(floor + 1);
        }
      }
      // Moved only here: a page that fails leaves the ones before it for the next try.
      before = cursor;
      hidden = lines.length ? 0 : hidden + read;
      const stopped = more && hidden >= MAX_HIDDEN;
      if (stopped) hidden = 0;
      return { lines: lines.reverse(), more: more && !stopped, stopped };
    };
  }

  /** The first lines from `at` on. With more after them, `end` is how far they go. */
  async function onFrom(at: Date): Promise<{ lines: LogEntry<LogMessage>[]; end?: number }> {
    const { ids, ceiling } = await runningFrom(at.getTime());
    if (ids.length === 0) return { lines: [] };
    const lines: LogEntry<LogMessage>[] = [];
    let after: string | undefined = cursorAt(at.getTime());
    let end: number | undefined;
    for (let page = 0; after && page < MAX_PAGES && lines.length < ENOUGH; page++) {
      const { hits = [], hasMore, nextAfter } = await fetchStoredLines(ids, { after });
      const all = hits.map(storedLine);
      lines.push(...all.filter(keep));
      end = hasMore ? all.at(-1)?.date.getTime() : undefined;
      after = hasMore ? nextAfter : undefined;
    }
    if (ceiling === undefined || (end !== undefined && end <= ceiling)) return { lines, end };
    return { lines: lines.filter((l) => l.date.getTime() <= ceiling), end: ceiling };
  }

  return { backFrom, onFrom };
}
