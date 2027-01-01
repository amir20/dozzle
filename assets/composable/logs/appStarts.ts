import type { Container } from "@/models/Container";
import { MARKER_START_SLACK_MS } from "./updateMarkers";

/** When the app last started: its newest container, or that one again after a restart. */
export function latestStart(containers: Pick<Container, "startedAt">[]): number | undefined {
  // Docker leaves the zero time on a container that never ran.
  const times = containers.filter((c) => c.startedAt.getFullYear() > 1).map((c) => c.startedAt.getTime());
  return times.length ? Math.max(...times) : undefined;
}

/**
 * The start before `latest`, or before the lines being read once those are older. `opened` is the
 * moment the log was opened on: its own start is the one being read, not the one before it.
 */
export function previousStart(
  deploys: { at: number }[],
  latest: number | undefined,
  reading?: number,
  opened?: number,
): number | undefined {
  // The newest container's own deploy is the latest start, a moment apart.
  const before = Math.min((latest ?? Infinity) - MARKER_START_SLACK_MS, reading ?? Infinity);
  return deploys.findLast(({ at }) => at < before && at !== opened)?.at;
}
