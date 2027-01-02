import type { Container } from "@/models/Container";
import type { App } from "@/models/appKey";
import {
  fetchFindings,
  useFindingsScope,
  type CloudFinding,
  type CloudFindingsResult,
} from "@/composable/cloud/cloudFindings";
import type { Attention } from "@/composable/containers/attention";

export type HomeAttention =
  | (Attention & { findings?: CloudFinding[] })
  | { kind: "finding"; key: string; app: App; lead: Container; findings: CloudFinding[] };

const SEVERITY = ["high", "medium", "low"];
const bySeverity = (a: CloudFinding, b: CloudFinding) => SEVERITY.indexOf(a.severity) - SEVERITY.indexOf(b.severity);

/** What Cloud found, put under the broken app it is about, or in one row for each app that is running. */
export function withFindings(broken: Attention[], apps: App[], findings: CloudFinding[]): HomeAttention[] {
  const left = new Set(findings);
  const take = ({ copies }: App) => {
    const its = [...left].filter((f) =>
      f.containers.some((x) => copies.some((c) => c.host === x.host && c.id === x.id)),
    );
    its.forEach((f) => left.delete(f));
    return its.sort(bySeverity);
  };
  const rows: HomeAttention[] = broken.map((item) =>
    item.kind === "app" ? { ...item, findings: take(item.app) } : item,
  );
  const running: Extract<HomeAttention, { kind: "finding" }>[] = [];
  for (const app of apps) {
    const its = take(app);
    if (!its.length) continue;
    const lead = app.copies.find((c) => its[0].containers.some((x) => c.host === x.host && c.id === x.id))!;
    running.push({ kind: "finding", key: `finding/${app.key}`, app, lead, findings: its });
  }
  return [...rows, ...running.sort((a, b) => bySeverity(a.findings[0], b.findings[0]))];
}

// A review runs once a day, or once a week. One older than that says nothing about now.
const REVIEW_FRESH = 8 * 24 * 60 * 60 * 1000;

// Kept between visits, so coming back to the page does not push everything down once they are in again.
const result = ref<CloudFindingsResult>();
const answered = ref(false);

/** The findings still open on this instance, kept fresh while the home page is open. */
export function useHomeFindings() {
  const { linked } = useCloudSurface();
  const { cloudConfig } = useCloudConfig();
  const { panel } = useCloudRail();
  const { ready } = storeToRefs(useContainerStore());
  const scope = useFindingsScope();
  const { hosts } = useHosts();

  let request = 0;
  async function load() {
    const mine = ++request;
    let next: CloudFindingsResult | undefined;
    if (linked.value && ready.value && scope.value.length) {
      next = await fetchFindings(scope.value, "new").catch(() => undefined);
    }
    if (mine !== request) return;
    result.value = next;
    answered.value ||= ready.value;
  }
  watch(() => linked.value && ready.value && scope.value.map((c) => `${c.host}/${c.id}`).join(), load, {
    immediate: true,
  });
  useIntervalFn(load, 10 * 60 * 1000);
  // One may have been ignored in there.
  watch(panel, (open) => !open && load());

  /** When the logs were last reviewed, if that review covered everything and left nothing open. */
  const clearSince = computed(() => {
    const { findings, truncated, lastScanAt } = result.value ?? {};
    // A host that is away may have anything wrong with it.
    if (!Object.values(hosts.value).every((host) => host.available)) return undefined;
    // With streaming off, nothing logged since then was read.
    if (!cloudConfig.value?.streamLogs || !lastScanAt || truncated || findings?.length) return undefined;
    const at = new Date(lastScanAt / 1e6);
    return Date.now() - +at < REVIEW_FRESH ? at : undefined;
  });

  /** Cloud reads these logs and has not said yet what it found. */
  const waiting = computed(() => linked.value && !!cloudConfig.value?.streamLogs && !answered.value);

  return { waiting, findings: computed(() => result.value?.findings ?? []), clearSince };
}
