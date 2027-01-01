/**
 * @vitest-environment jsdom
 */
import { RouterLinkStub, shallowMount } from "@vue/test-utils";
import { describe, expect, test, vi } from "vitest";
import { ref } from "vue";
import { createI18n } from "vue-i18n";
import { containerFixture } from "@/testing/containerFixture";
import ContainerLogHeader from "./ContainerLogHeader.vue";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [], enableCloud: true, canLinkCloud: true },
  withBase: (p: string) => p,
}));
vi.mock("@/composable/logs/logContext", async (original) => ({
  ...(await original<object>()),
  useLoggingContext: () => ({ caughtUp: ref(true) }),
}));

const { cloudConfig } = useCloudConfig();

const render = () =>
  shallowMount(ContainerLogHeader, {
    props: {
      container: containerFixture({ id: "c1", name: "backup", state: "exited", exitCode: 1 }),
      timeRange: { kind: "live" },
    },
    global: {
      stubs: { RouterLink: RouterLinkStub },
      plugins: [createI18n({ legacy: false, locale: "en", missingWarn: false, fallbackWarn: false })],
    },
  });

describe("<ContainerLogHeader /> of a stopped container", () => {
  test("makes no Cloud offer, since the log already asks about the crash", () => {
    cloudConfig.value = null;
    expect(render().findComponent(RouterLinkStub).exists()).toBe(false);
  });

  test("leaves a phone's row to the name", () => {
    cloudConfig.value = { prefix: "x", linked: true, streamLogs: true };
    expect(render().get("stopped-container-stat-stub").classes()).toContain("max-sm:hidden");
  });
});
