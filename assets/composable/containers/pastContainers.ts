import type { App } from "@/models/appKey";
import type { RemovedContainer } from "@/types/generated/container";
import type { LogEntry, LogMessage } from "@/models/LogEntry";
import { baseContainerName } from "@/composable/containers/baseContainerName";
import { mergeRemoved } from "@/composable/containers/removedHistory";
import { useCloudSearchHandoff } from "@/composable/cloud/cloudLogSearch";
import { fetchStoredLines, storedLine } from "@/composable/cloud/removedContainerLogs";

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

type Lines = LogEntry<LogMessage>[];
// Lines one read aims for, and the most times it asks for them.
const ENOUGH = 50;
const MAX_ROUNDS = 5;
// Containers asked at once, reached by doubling: many short-lived ones in a row would each cost a wait.
// shortcut: 50 whose end nobody saw take about 14 waits before the first line; needs Cloud to say when each ended.
const MAX_AT_ONCE = 4;
// A filter that matches nothing stops here instead of reading all Cloud has. The next call reads on.
const MAX_HIDDEN = 5000;

/** `stopped` when it gave up on a filter that matches nothing, with more to read. */
export type PastPage = { lines: Lines; more: boolean; stopped?: boolean };

/**
 * Reads the lines Dozzle Cloud kept of removed containers, all of them as one log, back
 * from the newest. A line is handed out only once every container has been read back that
 * far, so the containers holding the others up are asked for more. Lines `keep` turns
 * down are read past.
 */
export function pastLogReader(
  list: () => Promise<RemovedContainer[]>,
  keep: (line: LogEntry<LogMessage>) => boolean = () => true,
) {
  // `reach` is how far back a container has been read, starting from when it ended.
  let readers: { id: string; reach: number; before: string; lines: Lines }[] | undefined;
  let hidden = 0;
  let atOnce = 1;

  return async function next(): Promise<PastPage> {
    readers ??= (await list()).map((r) => ({
      id: r.id,
      reach: endedAt(r) ?? Infinity,
      before: "",
      lines: [],
    }));
    for (let asked = 0; ; asked++) {
      const reach = Math.max(-Infinity, ...readers.map((r) => r.reach));
      const ready = readers.flatMap((r) => r.lines.filter((l) => l.date.getTime() >= reach));
      const lines = ready.filter(keep);
      const more = reach > -Infinity;
      if (!more || lines.length >= ENOUGH || asked === MAX_ROUNDS) {
        // Taken out only here: a page that fails leaves them for the next try.
        for (const r of readers) r.lines = r.lines.filter((l) => l.date.getTime() < reach);
        hidden = lines.length ? 0 : hidden + ready.length;
        // Cloud answers newest first, also within one millisecond, which the sort leaves as it finds it.
        lines.reverse().sort((a, b) => a.date.getTime() - b.date.getTime());
        const stopped = more && hidden >= MAX_HIDDEN;
        if (stopped) hidden = 0;
        return { lines, more: more && !stopped, stopped };
      }
      const behind = readers
        .filter((r) => r.reach > -Infinity)
        .sort((a, b) => b.reach - a.reach)
        .slice(0, atOnce);
      atOnce = Math.min(atOnce * 2, MAX_AT_ONCE);
      const pages = await Promise.allSettled(
        behind.map(async (r) => {
          const page = await fetchStoredLines(r.id, r.before);
          const older = (page.hits ?? []).map(storedLine);
          r.lines.push(...older);
          r.before = page.nextBefore ?? "";
          r.reach = page.hasMore && r.before && older.length ? older.at(-1)!.date.getTime() : -Infinity;
        }),
      );
      // Thrown once all are in: a page still on its way would be asked for twice by the next try.
      const failed = pages.find((p) => p.status === "rejected");
      if (failed) throw failed.reason;
    }
  };
}
