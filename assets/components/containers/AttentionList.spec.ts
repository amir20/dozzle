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
    ["Cloud is linked", true, true],
    ["the viewer can't link it", false, false],
  ])("offers nothing when %s", (_, isLinked, mayLink) => {
    linked.value = isLinked;
    canLink.value = mayLink;
    expect(render(1).find("[data-testid=ask-crash]").exists()).toBe(false);
  });

  test("shows the first five until asked for all", async () => {
    const wrapper = render(7);
    expect(wrapper.findAll("[data-testid=attention]")).toHaveLength(5);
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
});
