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

/** The newest of `above`, containers the app has replaced, that `next` took over from. */
function takenOver(app: App, above: Run[], next: Run, slack: number) {
  // Where nothing saw it end, the next one of its name tells: two containers do not run under one
  // name, unless a label gives every copy the same.
  const shared = new Set(app.copies.map((c) => c.name)).size < app.copies.length;
  const ended = (r: Run) => (r.end === undefined ? !shared && r.name === next.name : r.end <= next.start + slack);
  // A Swarm task is followed by one in its slot, or on its node when every copy has the service's name.
  const follows = (r: Run) => !app.key?.startsWith("swarm/") || (shared ? r.host === next.host : r.name === next.name);
  // Copies of one version that ran side by side did not replace each other.
  return above
    .filter((r) => r.start < next.start && (r.version !== next.version || (follows(r) && ended(r))))
    .reduce<Run | undefined>((latest, r) => (latest && latest.start >= r.start ? latest : r), undefined);
}

/**
 * When each new container took over from one the app has replaced, once an update however many
 * copies it has. `starts` is when the ones began that this Dozzle did not see go, which only Dozzle
 * Cloud knows; without it such a one is only something the next one replaced.
 */
export function deployMarks(app: App, past: RemovedContainer[], starts: Map<string, number> = new Map()) {
  const created = new Map(app.all.map((c) => [c.id, c.created.getTime()]));
  for (const r of past) if (r.created) created.set(r.id, new Date(r.created).getTime());
  const began = (r: Run) => created.get(r.id) ?? starts.get(r.id);
  const runs = [...runsOf(app, past).values()]
    .map((r) => ({ ...r, known: began(r) !== undefined, start: began(r) ?? (r.end ?? Infinity) - 1 }))
    .sort((a, b) => a.start - b.start);

  const marks: { at: number; from: string; to: string }[] = [];
  const above: Run[] = [];
  let marked: Run | undefined;
  for (const run of runs) {
    const before = run.known ? takenOver(app, above, run, UPDATE_MS) : undefined;
    if (run.replaced) above.push(run);
    if (!before || (marked && before.start < marked.start)) continue;
    marked = run;
    marks.push({ at: run.start, ...labelsOf(before.image, run.image) });
  }
  return marks;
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

  const above: Run[] = [];
  // The first container of the latest update marked: older ones have had their row.
  let marked: Run | undefined;
  return messages.flatMap((entry) => {
    const run = first.get(entry);
    if (!run) return [entry];
    const before = takenOver(app, above, run, SLACK_MS);
    if (run.replaced) above.push(run);
    if (!before || (marked && before.start < marked.start)) return [entry];
    marked = run;
    if (updated.has(run.id)) return [entry];
    const { from, to } = labelsOf(before.image, run.image);
    return [new ReplacedLogEntry(entry, from, to, before), entry];
  });
}
