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

/**
 * The removed containers that ran the app before, newest first: the ones this Dozzle saw
 * go, and with `load` the ones Dozzle Cloud remembers.
 */
export function usePastContainers(app: Ref<Pick<App, "key" | "all">>) {
  const store = useContainerStore();
  const { removedContainers, cloudRemoved } = storeToRefs(store);
  const { available } = useCloudSearchHandoff();
  const names = computed(() => new Set(app.value.all.map((c) => c.name)));

  const past = computed(() => {
    const present = new Set(app.value.all.filter((c) => c.state !== "deleted").map((c) => c.id));
    // A Swarm service moves between hosts. Anywhere else the same name on another host is another app.
    const host = app.value.key.startsWith("swarm/") ? undefined : app.value.all[0]?.host;
    return mergeRemoved(removedContainers.value, [...cloudRemoved.value.values()]).filter(
      (r) => !present.has(r.id) && (!host || r.host === host) && names.value.has(baseContainerName(r.name)),
    );
  });

  async function load() {
    if (!available.value) return;
    await Promise.all([...names.value].map(store.askRemoved));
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

/** `stopped` when it gave up on a filter that matches nothing, with more to read. */
export type PastPage = { lines: LogEntry<LogMessage>[]; more: boolean; stopped?: boolean };

/** The lines Dozzle Cloud kept of removed containers, all of them as one log. Lines `keep` turns down are read past. */
export function pastLog(
  list: () => Promise<RemovedContainer[]>,
  keep: (line: LogEntry<LogMessage>) => boolean = () => true,
) {
  const newest = async () => (await list()).slice(0, MAX_CONTAINERS);

  /** Reads back a page a call, from the newest line or from `at`. */
  function backFrom(at?: Date) {
    let before = at && cursorAt(at.getTime());
    let hidden = 0;
    return async function next(): Promise<PastPage> {
      const ids = (await newest()).map((r) => r.id);
      const lines: LogEntry<LogMessage>[] = [];
      let cursor = before;
      let more = ids.length > 0;
      let read = 0;
      for (let page = 0; more && page < MAX_PAGES && lines.length < ENOUGH; page++) {
        const { hits = [], hasMore, nextBefore } = await fetchStoredLines(ids, { before: cursor });
        lines.push(...hits.map(storedLine).filter(keep));
        read += hits.length;
        more = !!hasMore && !!nextBefore;
        cursor = nextBefore;
      }
      // Moved only here: a page that fails leaves the ones before it for the next try.
      before = cursor;
      hidden = lines.length ? 0 : hidden + read;
      const stopped = more && hidden >= MAX_HIDDEN;
      if (stopped) hidden = 0;
      return { lines: lines.reverse(), more: more && !stopped, stopped };
    };
  }

  /** The first page from `at` on. With more after it, `end` is how far it goes. */
  async function onFrom(at: Date): Promise<{ lines: LogEntry<LogMessage>[]; end?: number }> {
    const ids = (await newest()).filter((r) => (endedAt(r) ?? Infinity) >= at.getTime()).map((r) => r.id);
    if (ids.length === 0) return { lines: [] };
    const { hits = [], hasMore } = await fetchStoredLines(ids, { after: cursorAt(at.getTime()) });
    const lines = hits.map(storedLine);
    return { lines: lines.filter(keep), end: hasMore ? lines.at(-1)?.date.getTime() : undefined };
  }

  return { backFrom, onFrom };
}
