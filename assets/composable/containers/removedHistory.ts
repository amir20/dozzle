import type { MaybeRefOrGetter } from "vue";
import type { RemovedContainer } from "@/types/generated/container";
import { useCloudSearchHandoff } from "@/composable/cloud/cloudLogSearch";
import { baseContainerName } from "@/composable/containers/baseContainerName";

/** One page of /api/cloud/containers/removed. Mirrors cloud.RemovedPage in Go. */
export interface RemovedPage {
  containers: RemovedContainer[];
  /** The matches from this page on, this page included. */
  total: number;
  /** `before` for the next page; absent on the last one. */
  nextBefore?: number;
  /** How far back Cloud looked. The plan decides it, never Dozzle. */
  windowNs: number;
}

export type RemovedFilter = { name?: string; q?: string };

export async function fetchRemoved(
  filter: RemovedFilter & { before?: number; limit?: number },
  signal?: AbortSignal,
): Promise<RemovedPage> {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(filter)) if (value) params.set(key, String(value));
  const res = await fetch(withBase(`/api/cloud/containers/removed?${params}`), { signal });
  if (!res.ok) throw new Error(`removed containers: ${res.status}`);
  const body = await res.json();
  return {
    containers: body.containers ?? [],
    total: body.total ?? 0,
    nextBefore: body.nextBefore || undefined,
    windowNs: body.windowNs ?? 0,
  };
}

/**
 * What Cloud remembers past this Dozzle's own day, one page at a time, for a
 * filter (undefined for none: nothing is asked). Asked again whenever the filter
 * changes. Empty when Cloud can't be asked; the caller still has the store's
 * records.
 */
export function useRemovedHistory(filter: MaybeRefOrGetter<RemovedFilter | undefined>, limit: number) {
  const { available } = useCloudSearchHandoff();
  const items = shallowRef<RemovedContainer[]>([]);
  /** Matches Cloud holds past what is loaded. */
  const remaining = ref(0);
  const loading = ref(false);
  let next: number | undefined;
  let controller: AbortController | undefined;

  async function load(reset: boolean) {
    controller?.abort();
    const asked = toValue(filter);
    if (reset) {
      items.value = [];
      remaining.value = 0;
      next = undefined;
    }
    if (!asked || !available.value) return;
    const mine = (controller = new AbortController());
    loading.value = true;
    try {
      const page = await fetchRemoved({ ...asked, before: next, limit }, mine.signal);
      items.value = [...items.value, ...page.containers];
      useContainerStore().rememberRemoved(page.containers);
      remaining.value = Math.max(page.total - page.containers.length, 0);
      next = page.nextBefore;
    } catch (e) {
      // A menu with only the local records is still a menu.
      if (!mine.signal.aborted) console.warn(e);
    } finally {
      if (controller === mine) loading.value = false;
    }
  }

  watch([() => JSON.stringify(toValue(filter) ?? null), available], () => load(true), { immediate: true });
  onScopeDispose(() => controller?.abort());

  return { items, remaining, loading, loadMore: () => (next ? load(false) : Promise.resolve()) };
}

/** The store's records and Cloud's as one list, newest first. A record the store
 *  holds wins: it saw the removal itself. */
export function mergeRemoved(local: RemovedContainer[], cloud: RemovedContainer[]) {
  const byId = new Map(cloud.map((r) => [r.id, r]));
  for (const r of local) byId.set(r.id, r);
  return [...byId.values()].sort((a, b) => +new Date(b.removedAt) - +new Date(a.removedAt));
}

/** Ended badly: killed for memory or a non-zero exit. */
export const crashed = (r: RemovedContainer) => !!r.oomKilled || (r.exitCode ?? 0) !== 0;

/** Removed rows past `limit` folded into one count. Crashed ones come first, as the
 *  likelier reason to look back, then newest. */
export function foldRemoved(removed: RemovedContainer[], limit: number) {
  const sorted = [...removed].sort(
    (a, b) => Number(crashed(b)) - Number(crashed(a)) || +new Date(b.removedAt) - +new Date(a.removedAt),
  );
  return { shown: sorted.slice(0, limit), folded: Math.max(sorted.length - limit, 0), all: sorted };
}

/** A sidebar row: a live container or the newest removed copy of a name, with the
 *  other removed copies of that name folded under it. */
export type NameRow<L> =
  | { kind: "live"; item: L; copies: (L | RemovedContainer)[] }
  | { kind: "removed"; item: RemovedContainer; copies: RemovedContainer[] };

/**
 * One row per name. Every running container is a row of its own (replicas can share a
 * name); stopped ones and removed copies fold under the first row of their name, which
 * is a running one when any runs (callers list running first). A name that only has
 * removed copies is one row, its newest copy. Those rows past `limit` fold into a
 * count (see foldRemoved), crashed ones kept first.
 */
export function groupByName<L extends { name: string; state: string }>(
  live: L[],
  removed: RemovedContainer[],
  limit: number,
) {
  const byName = new Map<string, RemovedContainer[]>();
  for (const r of mergeRemoved([], removed)) {
    const name = baseContainerName(r.name);
    byName.set(name, [...(byName.get(name) ?? []), r]);
  }
  const rows: Extract<NameRow<L>, { kind: "live" }>[] = [];
  const heads = new Map<string, (typeof rows)[number]>();
  for (const item of live) {
    const name = baseContainerName(item.name);
    const head = heads.get(name);
    if (head && item.state !== "running") {
      head.copies.push(item);
      continue;
    }
    const row = { kind: "live" as const, item, copies: [] };
    rows.push(row);
    if (!head) heads.set(name, row);
  }
  for (const [name, head] of heads) {
    head.copies.push(...(byName.get(name) ?? []));
    byName.delete(name);
  }
  const { shown, folded, all } = foldRemoved(
    [...byName.values()].map((copies) => copies[0]),
    limit,
  );
  const row = (head: RemovedContainer): NameRow<L> => ({
    kind: "removed",
    item: head,
    copies: byName.get(baseContainerName(head.name))!.slice(1),
  });
  return { rows: rows as NameRow<L>[], shown: shown.map(row), all: all.map(row), folded };
}
