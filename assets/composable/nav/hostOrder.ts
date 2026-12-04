export const hostPinKey = (id: string) => `host:${id}`;
export const groupPinKey = (name: string) => `group:${name}`;

type Pinnable = { id: string; group?: string };

/**
 * Pinned first, otherwise stable: a host keeps its place among its peers. A group
 * counts as pinned when it is pinned itself or holds a pinned host, so pinning one
 * server lifts its whole section instead of leaving it at the top of a group that
 * sorts last. The ungrouped section ("") stays last within its tier.
 */
export function orderHosts<H extends Pinnable>(hosts: H[], pinned: Set<string>) {
  const isPinned = (h: H) => pinned.has(hostPinKey(h.id));
  const byPin = (list: H[]) => [...list.filter(isPinned), ...list.filter((h) => !isPinned(h))];

  const groups: Record<string, H[]> = {};
  for (const host of hosts) (groups[host.group ?? ""] ||= []).push(host);

  const rank = ([name, list]: [string, H[]]) =>
    (name && pinned.has(groupPinKey(name))) || list.some(isPinned) ? 0 : 1;

  const entries = Object.entries(groups)
    .map(([name, list]) => [name, byPin(list)] as [string, H[]])
    .sort((a, b) => rank(a) - rank(b) || (a[0] === "" ? 1 : b[0] === "" ? -1 : a[0].localeCompare(b[0])));

  return { flat: byPin(hosts), groups: entries };
}
