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

  const ids = (rows: ReturnType<typeof withFindings>) =>
    rows.map((r) => [r.kind, r.kind === "disk" ? [] : r.findings?.map((f) => f.id)]);

  test("keeps every finding about a broken app in its one row", () => {
    expect(ids(withFindings(broken, apps, [finding("login", "b1"), finding("disk", "b1")]))).toEqual([
      ["app", ["login", "disk"]],
    ]);
  });

  test("gives a running app one row for its findings, after what is broken", () => {
    const rows = withFindings(broken, apps, [
      finding("slow", "w1"),
      finding("disk", "w1"),
      finding("login", "b1", "w1"),
    ]);
    expect(ids(rows)).toEqual([
      ["app", ["login"]],
      ["finding", ["slow", "disk"]],
    ]);
  });

  test("leaves out a finding about a container the page does not have", () => {
    expect(withFindings([], apps, [finding("gone", "x9")])).toEqual([]);
  });
});
