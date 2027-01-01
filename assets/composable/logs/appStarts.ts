import type { Container } from "@/models/Container";
import { MARKER_START_SLACK_MS } from "./updateMarkers";

/** When the app last started: its newest container, or that one again after a restart. */
export function latestStart(containers: Pick<Container, "startedAt">[]): number | undefined {
  // Docker leaves the zero time on a container that never ran.
  const times = containers.filter((c) => c.startedAt.getFullYear() > 1).map((c) => c.startedAt.getTime());
  return times.length ? Math.max(...times) : undefined;
}

/** The start before `latest`, or before `reading` once the reader has gone back past that. */
export function previousStart(
  deploys: { at: number }[],
  latest: number | undefined,
  reading?: number,
): number | undefined {
  // The newest container's own deploy is the latest start, a moment apart.
  const before = Math.min((latest ?? Infinity) - MARKER_START_SLACK_MS, reading ?? Infinity);
  return deploys.findLast(({ at }) => at < before)?.at;
}

/**
 * The time being read, for stepping back from. None while following: a quiet app's screen reaches far
 * back. On the moment the log was opened on it is that one, not the top line, which is from before it.
 */
export function readingFrom(
  paused: boolean,
  visible: { from: Date; to: Date } | undefined,
  opened: number | undefined,
): number | undefined {
  if (!paused || !visible) return opened;
  const from = visible.from.getTime();
  const there = opened !== undefined && opened >= from - MARKER_START_SLACK_MS && opened <= visible.to.getTime();
  return there ? opened : from;
}
