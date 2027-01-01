import type { Container } from "@/models/Container";
import { MARKER_START_SLACK_MS } from "./updateMarkers";

/** When the app last started: its newest container, or that one again after a restart. */
export function latestStart(containers: Pick<Container, "startedAt">[]): number | undefined {
  // Docker leaves the zero time on a container that never ran.
  const times = containers.filter((c) => c.startedAt.getFullYear() > 1).map((c) => c.startedAt.getTime());
  return times.length ? Math.max(...times) : undefined;
}

/** Every start that can be gone to, oldest first. `created` is when the newest containers came to be, one of which is the latest start. */
export function allStarts(created: number[], latest: number | undefined): number[] {
  const starts = [...new Set(created)].sort((a, b) => a - b);
  if (latest === undefined) return starts;
  // The newest container is created a moment before it starts: one start, not two.
  const newest = starts.at(-1);
  if (newest !== undefined && latest - newest < MARKER_START_SLACK_MS) starts.pop();
  return [...starts, latest];
}

/** The start of the container being read, or on that start already, of the one before it. */
export function startBefore(starts: number[], reading: number | undefined): number | undefined {
  return starts.findLast((at) => at < (reading ?? Infinity));
}

// A container's first line comes a moment after it started.
const FIRST_LINE_MS = 2000;

/**
 * The time being read. None while following: a quiet app's screen reaches far back. On the
 * moment the log was opened on it is that one, not the top line, which is from before it.
 */
export function readingFrom(
  paused: boolean,
  visible: { from: Date; to: Date } | undefined,
  opened: number | undefined,
): number | undefined {
  if (!paused || !visible) return opened;
  const from = visible.from.getTime();
  const there = opened !== undefined && opened >= from - FIRST_LINE_MS && opened <= visible.to.getTime();
  return there ? opened : from;
}
