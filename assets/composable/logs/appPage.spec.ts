/**
 * @vitest-environment jsdom
 */
import { describe, expect, test } from "vitest";
import type { App } from "@/models/appKey";
import type { RemovedContainer } from "@/types/generated/container";
import { containerFixture } from "@/testing/containerFixture";
import { copyName, hiddenContainers } from "./appPage";

const c = (id: string, name: string) => containerFixture({ id, name });
const app = (copies: App["copies"], others: App["copies"] = [], key = "localhost/shop/web") =>
  ({ key, copies, all: [...others, ...copies] }) as App;
const hide = (a: App, ...names: string[]) => [...hiddenContainers(a, new Set(names))];

describe("hiddenContainers", () => {
  const [one, two] = [c("1", "shop-web-1"), c("2", "shop-web-2")];

  test("follows a copy to the container that replaces it", () => {
    expect(hide(app([one, two]), "shop-web-2")).toEqual(["2"]);
    // Compose moves the old one aside first.
    const old = c("2", "0123456789ab_shop-web-2");
    expect(hide(app([one], [old, c("3", "shop-web-2")]), "shop-web-2")).toEqual(["2", "3"]);
  });

  test("leaves out the removed containers it took over from", () => {
    const past = [
      { id: "old1", name: "shop-web-1" },
      { id: "old2", name: "shop-web-2" },
    ] as RemovedContainer[];
    expect([...hiddenContainers(app([one, two]), new Set(["shop-web-2"]), past)]).toEqual(["2", "old2"]);
  });

  test("tells copies that share a name apart by id", () => {
    const same = app([c("1", "web"), c("2", "web")]);
    expect(copyName(same, same.copies[0])).toBe("1");
    expect(hide(same, "2")).toEqual(["2"]);
  });

  test("hides nothing once only hidden copies are left", () => {
    expect(hide(app([two]), "shop-web-2")).toEqual([]);
    // A stopped Swarm task still listed has no lines to come.
    expect(hide(app([two], [one], "swarm/shop/web"), "shop-web-2")).toEqual([]);
  });

  test("keeps the choice while the one shown is being replaced", () => {
    expect(hide(app([two], [c("1", "0123456789ab_shop-web-1")]), "shop-web-2")).toEqual(["2"]);
  });
});
