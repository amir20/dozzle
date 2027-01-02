import type { LogHistogram } from "@/composable/logs/logHistogram";
import { readCloud } from "./readCloud";
import { volumeColumns, type VolumeBucket } from "./searchVolume";

/** What Dozzle Cloud stored for some containers over time, and when each one's first line was. */
export interface StoredVolume {
  counts: LogHistogram;
  starts: Map<string, number>;
}

// Cloud's own cap on one count.
export const MAX_COUNTED = 200;

/** Counts the stored lines of these containers, newest first, over everything Cloud has. Undefined when it has none. */
export async function fetchStoredVolume(ids: string[]): Promise<StoredVolume | undefined> {
  const res = await readCloud(`/api/cloud/logs/volume?ids=${ids.slice(0, MAX_COUNTED).join()}`);
  if (!res.ok) throw new Error(`log volume: ${res.status}`);
  const body: {
    volume: VolumeBucket[];
    stepNs: number;
    containers: { id: string; first: number }[];
  } = await res.json();
  const columns = volumeColumns(body.volume, body.stepNs, Date.now());
  if (!columns.length) return undefined;
  return {
    counts: {
      start: new Date(columns[0].start),
      width: body.stepNs / 1e6,
      total: columns.map((c) => c.total),
      errors: columns.map((c) => c.error),
    },
    starts: new Map(body.containers.map((c) => [c.id, c.first / 1e6])),
  };
}
