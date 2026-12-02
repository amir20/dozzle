import { describe, expect, it } from "vitest";
import { groupPinKey, hostPinKey, orderHosts } from "./hostOrder";

const h = (id: string, group?: string) => ({ id, group });
const ids = (list: { id: string }[]) => list.map((x) => x.id);
const names = (groups: [string, unknown][]) => groups.map(([name]) => name);

describe("orderHosts", () => {
  const hosts = [h("a", "Zeta"), h("b", "Alpha"), h("c"), h("d", "Alpha"), h("e", "Mid")];

  it("keeps the alphabetical order with ungrouped last when nothing is pinned", () => {
    const { groups, flat } = orderHosts(hosts, new Set());
    expect(names(groups)).toEqual(["Alpha", "Mid", "Zeta", ""]);
    expect(ids(flat)).toEqual(["a", "b", "c", "d", "e"]);
  });

  it("lifts a pinned group above the rest", () => {
    const { groups } = orderHosts(hosts, new Set([groupPinKey("Zeta")]));
    expect(names(groups)).toEqual(["Zeta", "Alpha", "Mid", ""]);
  });

  it("lifts the section of a pinned host and puts the host first in it", () => {
    const { groups, flat } = orderHosts(hosts, new Set([hostPinKey("d")]));
    expect(names(groups)).toEqual(["Alpha", "Mid", "Zeta", ""]);
    expect(ids(groups[0][1])).toEqual(["d", "b"]);
    expect(ids(flat)).toEqual(["d", "a", "b", "c", "e"]);
  });

  it("lifts the ungrouped section when it holds a pinned host", () => {
    const { groups } = orderHosts(hosts, new Set([hostPinKey("c"), groupPinKey("Mid")]));
    expect(names(groups)).toEqual(["Mid", "", "Alpha", "Zeta"]);
  });

  it("ignores pins for hosts and groups that no longer exist", () => {
    const { groups } = orderHosts(hosts, new Set([hostPinKey("gone"), groupPinKey("Gone")]));
    expect(names(groups)).toEqual(["Alpha", "Mid", "Zeta", ""]);
  });
});
