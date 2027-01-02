import type { App } from "@/models/appKey";
import type { ContainerUpdate } from "@/models/ContainerUpdate";
import { deployOf, mergeRecentDeploys, useRecentDeploys, type RecentDeploy } from "@/composable/cloud/recentDeploys";

/** A day of memory as /api/cloud/metrics/memory sends it. */
export interface MemoryHistory {
  /** When the first bucket starts and how wide each is, milliseconds. */
  since: number;
  bucket: number;
  /** Average bytes per bucket by host/id, oldest first, -1 where nothing was recorded. */
  containers: Record<string, number[]>;
}

export interface MemoryDay {
  /** Bytes per bucket, null where nothing was recorded. */
  usage: (number | null)[];
  /** Where in the day the app was updated, 0 to 1. */
  updates: number[];
}

/** An app's day: its copies added up, and when it was updated. */
export function memoryDayOf(
  { copies }: App,
  history: MemoryHistory,
  local: ContainerUpdate[],
  cloud: RecentDeploy[],
): MemoryDay | undefined {
  const lines = copies.flatMap((c) => {
    const line = history.containers[`${c.host}/${c.id}`];
    return line ? [line] : [];
  });
  if (!lines.length) return undefined;
  const usage = lines[0].map((_, i) => {
    const recorded = lines.map((line) => line[i]).filter((bytes) => bytes >= 0);
    return recorded.length ? recorded.reduce((a, b) => a + b) : null;
  });
  // One reading is no line.
  if (usage.filter((bytes) => bytes !== null).length < 2) return undefined;

  const isIts = (deploy: RecentDeploy) => copies.some((c) => deployOf(deploy, c));
  const updates = mergeRecentDeploys(local.filter(isIts), cloud.filter(isIts))
    .map(({ at }) => (Date.parse(at) - history.since) / (history.bucket * usage.length))
    .filter((at) => at >= 0 && at <= 1);
  return { usage, updates };
}

/** Each app's memory over the last day, by app key. Empty unless Cloud is linked and has some. */
export function useMemoryDays(apps: () => App[]) {
  const { linked } = useCloudSurface();
  const { recentUpdates } = storeToRefs(useContainerStore());
  const { cloudDeploys } = useRecentDeploys();
  const history = shallowRef<MemoryHistory>();

  let request = 0;
  async function load() {
    const mine = ++request;
    let next: MemoryHistory | undefined;
    if (linked.value && apps().length) {
      try {
        const res = await fetch(withBase("/api/cloud/metrics/memory"));
        // On a failure the last answer is still most of the day.
        next = res.ok ? await res.json() : history.value;
      } catch {
        next = history.value;
      }
    }
    if (mine === request) history.value = next;
  }
  // An update replaces the id the line is looked up by.
  watch(
    () =>
      linked.value &&
      apps()
        .flatMap(({ copies }) => copies.map((c) => c.id))
        .sort()
        .join(),
    load,
    { immediate: true },
  );
  useIntervalFn(load, 10 * 60 * 1000);

  return computed(() => {
    const days = new Map<string, MemoryDay>();
    if (!history.value) return days;
    for (const app of apps()) {
      const day = memoryDayOf(app, history.value, recentUpdates.value ?? [], cloudDeploys.value);
      if (day) days.set(app.key, day);
    }
    return days;
  });
}
