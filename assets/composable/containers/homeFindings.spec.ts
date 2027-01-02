/**
 * @vitest-environment jsdom
 */
import { flushPromises } from "@vue/test-utils";
import { afterEach, describe, expect, test, vi } from "vitest";
import { effectScope, ref } from "vue";
import { groupApps } from "@/models/appKey";
import { attention } from "@/composable/containers/attention";
import type { CloudFinding } from "@/composable/cloud/cloudFindings";
import { containerFixture } from "@/testing/containerFixture";
import { useHomeFindings, withFindings } from "./homeFindings";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [], enableCloud: true },
  withBase: (p: string) => p,
}));

vi.mock("@/stores/container", () => ({ useContainerStore: () => ({ ready: ref(true) }) }));
vi.mock("@/composable/cloud/cloudFindings", () => ({
  useFindingsScope: () => ({ value: [{ host: "h", id: "c", name: "web" }] }),
  fetchFindings: async () => ({ findings: [], truncated: false, lastScanAt: (Date.now() - 1000) * 1e6 }),
}));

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

describe("useHomeFindings", () => {
  const scope = effectScope();
  afterEach(() => scope.stop());

  test("calls the logs clear only while Cloud receives them", async () => {
    const { cloudConfig } = useCloudConfig();
    cloudConfig.value = { prefix: "x", linked: true, streamLogs: true };
    const { clearSince, waiting } = scope.run(useHomeFindings)!;
    expect(waiting.value).toBe(true);
    await flushPromises();
    expect(waiting.value).toBe(false);
    expect(clearSince.value).toBeInstanceOf(Date);

    // A host that is away may have anything wrong with it.
    const { hosts } = useHosts();
    hosts.value = { nas: { id: "nas", name: "nas", available: false } } as never;
    expect(clearSince.value).toBeUndefined();
    hosts.value.nas.available = true;
    expect(clearSince.value).toBeInstanceOf(Date);

    cloudConfig.value.streamLogs = false;
    expect(clearSince.value).toBeUndefined();
  });
});
