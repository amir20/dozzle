/**
 * @vitest-environment jsdom
 */
import { mount, RouterLinkStub } from "@vue/test-utils";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { ref } from "vue";
import { createI18n } from "vue-i18n";
import { groupApps } from "@/models/appKey";
import { attention } from "@/composable/containers/attention";
import { dismissedHomeAsk } from "@/composable/app/storage";
import { containerFixture } from "@/testing/containerFixture";
import { openFinding, type CloudFinding } from "@/composable/cloud/cloudFindings";
import type { HomeAttention } from "@/composable/containers/homeFindings";
import AttentionList from "./AttentionList.vue";

vi.mock("@/stores/config", () => ({ __esModule: true, default: { base: "", hosts: [] }, withBase: (p: string) => p }));
const linked = ref(false);
const canLink = ref(true);
vi.mock("@/composable/cloud/cloudSurface", () => ({ useCloudSurface: () => ({ linked, canLink }) }));

const openRail = vi.fn();
vi.mock("@/composable/cloud/cloudRail", () => ({ useCloudRail: () => ({ openRail }) }));

const broken = (count: number) =>
  attention(
    groupApps(
      Array.from({ length: count }, (_, i) =>
        containerFixture({ id: `c${i}`, name: `job-${i}`, state: "exited", exitCode: 1 }),
      ),
      { hostName: () => "host", stopped: true },
    ),
    [],
  );
const render = (count: number, items: HomeAttention[] = broken(count)) =>
  mount(AttentionList, {
    props: { items },
    global: {
      plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
      stubs: { RouterLink: RouterLinkStub, AskWhyCrashed: { template: "<i data-testid='ask-crash' />" } },
    },
  });

beforeEach(() => {
  linked.value = false;
  canLink.value = true;
  dismissedHomeAsk.value = false;
});

describe("<AttentionList />", () => {
  test("offers Cloud once, under the first crash, until it is hidden", async () => {
    const wrapper = render(3);
    expect(wrapper.findAll("[data-testid=ask-crash]")).toHaveLength(1);
    await wrapper.find("[data-testid=hide-ask]").trigger("click");
    expect(wrapper.find("[data-testid=ask-crash]").exists()).toBe(false);
    expect(render(3).find("[data-testid=ask-crash]").exists()).toBe(false);
  });

  test.each([
    ["restarting", true],
    ["unhealthy", false],
  ])("an app that is %s gets the question: %s", (trouble, asked) => {
    const item = { ...broken(1)[0], trouble } as HomeAttention;
    expect(render(1, [item]).find("[data-testid=ask-crash]").exists()).toBe(asked);
  });

  test.each([
    ["Cloud is linked", true, true],
    ["the viewer can't link it", false, false],
  ])("offers nothing when %s", (_, isLinked, mayLink) => {
    linked.value = isLinked;
    canLink.value = mayLink;
    expect(render(1).find("[data-testid=ask-crash]").exists()).toBe(false);
  });

  test("shows the first three until asked for all", async () => {
    const wrapper = render(7);
    expect(wrapper.findAll("[data-testid=attention]")).toHaveLength(3);
    await wrapper.findAll("button").at(-1)!.trigger("click");
    expect(wrapper.findAll("[data-testid=attention]")).toHaveLength(7);
  });

  test("opens Cloud's panel on the finding shown under an app", async () => {
    const finding = { id: "f1", severity: "high", headline: "Could not log in to postgres" } as CloudFinding;
    const wrapper = render(1, [{ ...broken(1)[0], findings: [finding] } as HomeAttention]);
    const button = wrapper.get("[data-testid=finding]");
    expect(button.text()).toBe("Could not log in to postgres");
    await button.trigger("click");
    expect(openFinding.value).toBe("f1");
    expect(openRail).toHaveBeenCalledWith("findings");
  });

  test("says once which app a finding is about, and how many more it has", async () => {
    const { app, lead } = broken(1)[0] as Extract<HomeAttention, { kind: "app" }>;
    const findings = [
      { id: "f1", severity: "high", lastSeenAt: 1e18, headline: `${lead.name} uses high memory` },
      { id: "f2", severity: "low", lastSeenAt: 1e18, headline: "Slow queries" },
    ] as CloudFinding[];
    const row = render(0, [{ kind: "finding", key: "k", app, lead, findings }]).get("[data-testid=finding]");
    expect(row.text()).toContain("Uses high memory");
    expect(row.text()).toContain("+1");
    expect(row.text().split(lead.name)).toHaveLength(2);
    await row.trigger("click");
    expect(openFinding.value).toBe("f1");
  });
});
