import { DeployLogEntry, ReplacedLogEntry, type LogEntry, type LogMessage } from "@/models/LogEntry";
import type { App } from "@/models/appKey";
import type { RemovedContainer } from "@/types/generated/container";
import { isStopped } from "@/models/Container";
import { updateLabels } from "@/models/ContainerUpdate";
import { isStreamLog } from "@/composable/cloud/alertMerger";
import { baseContainerName } from "@/composable/containers/baseContainerName";
import { endedAt } from "@/composable/containers/pastContainers";

// One container of the app, still here or not.
type Run = {
  id: string;
  host: string;
  name: string;
  image: string;
  /** Differs between two containers of the app when an update came between them. */
  version: string;
  start: number;
  /** Undefined while it runs, or when nothing saw it end. */
  end?: number;
  replaced: boolean;
  removed?: RemovedContainer;
};

/** The two versions. A digest on one side alone tells nothing apart: Swarm adds it on some updates and not on others. */
function labelsOf(from: string, to: string) {
  // An engine lists a container by image id once its tag moved on, and the tag it had is lost.
  if ([from, to].some((image) => /^(sha256:)?[0-9a-f]{12,64}$/.test(image))) return { from: "", to: "" };
  const digests = from.includes("@") && to.includes("@") ? { fromDigest: from, toDigest: to } : {};
  return updateLabels({ fromRef: from, imageRef: to, ...digests });
}
const isSet = (date: Date) => date.getFullYear() > 1;
// Engines stamp the stop and the next start separately.
const SLACK_MS = 2000;

function runsOf(app: App, past: RemovedContainer[]) {
  const current = new Set(app.copies.map((c) => c.id));
  const runs = new Map<string, Run>();
  for (const c of app.all) {
    runs.set(c.id, {
      id: c.id,
      host: c.host,
      name: c.name,
      image: c.image,
      version: c.labels["pod-template-hash"] ?? c.image,
      start: (isSet(c.startedAt) ? c.startedAt : c.created).getTime(),
      end: isStopped(c) && isSet(c.finishedAt) ? c.finishedAt.getTime() : undefined,
      replaced: !current.has(c.id),
    });
  }
  // Nothing keeps when a removed one started; its first line on screen stands in.
  for (const r of past) {
    runs.set(r.id, {
      id: r.id,
      host: r.host,
      name: baseContainerName(r.name),
      image: r.image,
      version: r.image,
      start: Infinity,
      end: endedAt(r),
      replaced: true,
      removed: r,
    });
  }
  return runs;
}

// How far apart the old one's end and the new one's creation can be in one update.
const UPDATE_MS = 5 * 60_000;

/** When a new container took over from one the app has replaced, once an update however many copies it has. */
export function replacedAt(app: App, past: RemovedContainer[] = []): { at: number; from: string; to: string }[] {
  const gone = [...runsOf(app, past).values()].filter((r) => r.replaced && r.end !== undefined);
  const marks: { at: number; from: string; to: string }[] = [];
  for (const c of app.all.toSorted((a, b) => a.created.getTime() - b.created.getTime())) {
    const at = c.created.getTime();
    const before = gone.find((r) => r.id !== c.id && Math.abs(r.end! - at) < UPDATE_MS);
    if (!before || at - (marks.at(-1)?.at ?? -Infinity) < UPDATE_MS) continue;
    marks.push({ at, ...labelsOf(before.image, c.image) });
  }
  return marks;
}

/**
 * The marks for the volume strip: containers still here are marked whether their lines are loaded
 * or not, and `rows`, the ones in the log, add what only those lines tell.
 */
export function replacementMarks(
  app: App,
  past: RemovedContainer[],
  rows: { by: string; at: number; from: string; to: string }[],
) {
  const there = replacedAt(app, past);
  // A row is dated by the first line, which a quiet container can write long after it was created.
  const dated = rows.map(({ by, ...row }) => ({
    ...row,
    at: app.all.find((c) => c.id === by)?.created.getTime() ?? row.at,
  }));
  return [...dated.filter((row) => !there.some((mark) => Math.abs(mark.at - row.at) < UPDATE_MS)), ...there];
}

/**
 * Adds a row where the log goes from a container the app has replaced to a newer one,
 * once an update however many copies it replaced. An update marker already says it. Built
 * from the lines on screen, so it moves up with the container's first line as older ones load.
 */
export function markReplaced(
  messages: LogEntry<LogMessage>[],
  app: App,
  past: RemovedContainer[] = [],
): LogEntry<LogMessage>[] {
  const runs = runsOf(app, past);
  if (![...runs.values()].some((r) => r.replaced)) return messages;

  const updated = new Set<string>();
  const first = new Map<LogEntry<LogMessage>, Run>();
  const seen = new Set<string>();
  for (const m of messages) {
    if (m instanceof DeployLogEntry) updated.add(m.containerID);
    const run = runs.get(m.containerID);
    if (!run || seen.has(run.id) || !isStreamLog(m)) continue;
    seen.add(run.id);
    first.set(m, run);
    run.start = Math.min(run.start, m.date.getTime());
  }

  // Where nothing saw it end, the next one of its name tells: two containers do not run under one
  // name, unless a label gives every copy the same.
  const shared = new Set(app.copies.map((c) => c.name)).size < app.copies.length;
  const endedBefore = (r: Run, next: Run) =>
    r.end === undefined ? !shared && r.name === next.name : r.end <= next.start + SLACK_MS;

  const above: Run[] = [];
  // The first container of the latest update marked: older ones have had their row.
  let marked: Run | undefined;
  return messages.flatMap((entry) => {
    const run = first.get(entry);
    if (!run) return [entry];
    // Copies of one version that ran side by side did not replace each other.
    const before = above
      .filter((r) => r.start < run.start && (r.version !== run.version || endedBefore(r, run)))
      .reduce<Run | undefined>((latest, r) => (latest && latest.start >= r.start ? latest : r), undefined);
    if (run.replaced) above.push(run);
    if (!before || (marked && before.start < marked.start)) return [entry];
    marked = run;
    if (updated.has(run.id)) return [entry];
    const { from, to } = labelsOf(before.image, run.image);
    return [new ReplacedLogEntry(entry, from, to, before), entry];
  });
}
