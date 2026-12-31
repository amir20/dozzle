import type { App } from "@/models/appKey";
import type { RemovedContainer } from "@/types/generated/container";
import type { LogEntry, LogMessage } from "@/models/LogEntry";
import { baseContainerName } from "@/composable/containers/baseContainerName";
import { fetchRemoved, mergeRemoved } from "@/composable/containers/removedHistory";
import { useCloudSearchHandoff } from "@/composable/cloud/cloudLogSearch";
import { fetchStoredLines, storedLine } from "@/composable/cloud/removedContainerLogs";

/** When the container last ran. Undefined when nothing saw it end: Cloud then only knows when it last heard of it. */
export function endedAt(r: RemovedContainer): number | undefined {
  if (r.fromCloud) return undefined;
  const finished = new Date(r.finishedAt);
  return (finished.getFullYear() > 1 ? finished : new Date(r.removedAt)).getTime();
}

// The server gives 50 a page. shortcut: stops at 500 updates of one app, raise it if anyone scrolls that far.
const MAX_PAGES = 10;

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
    await Promise.all(
      [...names.value].map(async (name) => {
        let before: number | undefined;
        for (let page = 0; page < MAX_PAGES; page++) {
          const got = await fetchRemoved({ name, before });
          store.rememberRemoved(got.containers);
          if (!(before = got.nextBefore)) return;
        }
      }),
    );
  }

  return { past, load };
}

type Lines = LogEntry<LogMessage>[];
// Lines one read aims for, and the most requests it makes for them.
const ENOUGH = 50;
const MAX_REQUESTS = 5;
// A filter that matches nothing stops here instead of reading all Cloud has. Scrolling again reads on.
const MAX_HIDDEN = 5000;

/**
 * Reads the lines Dozzle Cloud kept of removed containers, all of them as one log, back
 * from the newest. A line is handed out only once every container has been read back that
 * far, and only the container holding the others up is asked for more. Lines `keep` turns
 * down are read past.
 */
export function pastLogReader(
  list: () => Promise<RemovedContainer[]>,
  keep: (line: LogEntry<LogMessage>) => boolean = () => true,
) {
  // `reach` is how far back a container has been read, starting from when it ended.
  let readers: { id: string; reach: number; before: string; lines: Lines }[] | undefined;
  let hidden = 0;

  return async function next(): Promise<{ lines: Lines; more: boolean }> {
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
      if (!more || lines.length >= ENOUGH || asked === MAX_REQUESTS) {
        // Taken out only here: a page that fails leaves them for the next try.
        for (const r of readers) r.lines = r.lines.filter((l) => l.date.getTime() < reach);
        hidden = lines.length ? 0 : hidden + ready.length;
        lines.sort((a, b) => a.date.getTime() - b.date.getTime());
        return { lines, more: more && hidden < MAX_HIDDEN };
      }
      const behind = readers.find((r) => r.reach === reach)!;
      const page = await fetchStoredLines(behind.id, behind.before);
      const older = (page.hits ?? []).map(storedLine);
      behind.lines.push(...older);
      behind.before = page.nextBefore ?? "";
      behind.reach = page.hasMore && behind.before && older.length ? older.at(-1)!.date.getTime() : -Infinity;
    }
  };
}
