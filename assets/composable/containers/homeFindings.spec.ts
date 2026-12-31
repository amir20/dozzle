/**
 * @vitest-environment jsdom
 */
import { describe, expect, test, vi } from "vitest";
import { groupApps } from "@/models/appKey";
import { attention } from "@/composable/containers/attention";
import type { CloudFinding } from "@/composable/cloud/cloudFindings";
import { containerFixture } from "@/testing/containerFixture";
import { withFindings } from "./homeFindings";

vi.mock("@/stores/config", () => ({ __esModule: true, default: { base: "", hosts: [] }, withBase: (p: string) => p }));

const apps = groupApps(
  [
    containerFixture({ id: "b1", name: "backup", state: "exited", exitCode: 1, finishedAt: new Date() }),
    containerFixture({ id: "w1", name: "web" }),
  ],
  { hostName: () => "host", stopped: true },
);
const { host } = apps[0].copies[0];
const finding = (id: string, ...ids: string[]) =>
  ({ id, severity: "medium", headline: id, containers: ids.map((c) => ({ host, id: c, name: c })) }) as CloudFinding;

describe("withFindings", () => {
  const broken = attention(apps, []);

  test("puts a finding under the broken app it is about, once", () => {
    const rows = withFindings(broken, apps, [finding("login failed", "b1")]);
    expect(rows).toHaveLength(1);
    expect(rows[0]).toMatchObject({ kind: "app", finding: { id: "login failed" } });
  });

  test("gives a running app a row for each of its findings, after what is broken", () => {
    const rows = withFindings(broken, apps, [
      finding("slow", "w1"),
      finding("disk", "w1"),
      finding("login", "b1", "w1"),
    ]);
    expect(rows.map((r) => [r.kind, "finding" in r && r.finding?.id])).toEqual([
      ["app", "login"],
      ["finding", "slow"],
      ["finding", "disk"],
    ]);
  });

  test("leaves out a finding about a container the page does not have", () => {
    expect(withFindings([], apps, [finding("gone", "x9")])).toEqual([]);
  });
});
