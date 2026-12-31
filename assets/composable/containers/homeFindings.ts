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
  | (Attention & { finding?: CloudFinding })
  | { kind: "finding"; key: string; app: App; lead: Container; finding: CloudFinding };

/** What Cloud found, put under the broken app it is about, or in a row of its own when that app is running. */
export function withFindings(broken: Attention[], apps: App[], findings: CloudFinding[]): HomeAttention[] {
  const left = new Set(findings);
  const isAbout = (finding: CloudFinding, container: Container) =>
    finding.containers.some((c) => c.host === container.host && c.id === container.id);

  const rows: HomeAttention[] = broken.map((item) => {
    if (item.kind !== "app") return item;
    const finding = [...left].find((f) => item.app.copies.some((c) => isAbout(f, c)));
    if (!finding) return item;
    left.delete(finding);
    return { ...item, finding };
  });
  for (const finding of left) {
    for (const app of apps) {
      const lead = app.copies.find((c) => isAbout(finding, c));
      if (!lead) continue;
      rows.push({ kind: "finding", key: `finding/${finding.id}`, app, lead, finding });
      break;
    }
  }
  return rows;
}

// A review runs once a day, or once a week. One older than that says nothing about now.
const REVIEW_FRESH = 8 * 24 * 60 * 60 * 1000;

/** The findings still open on this instance, kept fresh while the home page is open. */
export function useHomeFindings() {
  const { linked } = useCloudSurface();
  const { panel } = useCloudRail();
  const { ready } = storeToRefs(useContainerStore());
  const scope = useFindingsScope();
  const result = ref<CloudFindingsResult>();

  let request = 0;
  async function load() {
    const mine = ++request;
    let next: CloudFindingsResult | undefined;
    if (linked.value && ready.value && scope.value.length) {
      next = await fetchFindings(scope.value, "new").catch(() => undefined);
    }
    if (mine === request) result.value = next;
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
    if (!lastScanAt || truncated || findings?.length) return undefined;
    const at = new Date(lastScanAt / 1e6);
    return Date.now() - +at < REVIEW_FRESH ? at : undefined;
  });

  return { findings: computed(() => result.value?.findings ?? []), clearSince };
}
