/** @vitest-environment jsdom */
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { reactive, ref } from "vue";
import { ComplexLogEntry, GroupedLogEntry, SimpleLogEntry } from "@/models/LogEntry";
import { useToast } from "@/composable/app/toast";
import { allLevels, loggingContextKey } from "@/composable/logs/logContext";
import { containerFixture } from "@/testing/containerFixture";
import LogActions from "./LogActions.vue";

const canLink = ref(false);
const copyMock = vi.fn(async (_text: string) => {});

vi.mock("@/stores/config", () => ({
  default: { base: "", hosts: [{ id: "host", name: "test host" }] },
  withBase: (path: string) => path,
}));

vi.mock("@/composable/app/clipboard", () => ({
  useCopy: () => ({ copy: copyMock }),
}));

vi.mock("@/composable/app/drawer", () => ({
  useDrawer: () => vi.fn(),
}));

vi.mock("@/composable/cloud/cloudSurface", () => ({
  useCloudSurface: () => ({ linked: ref(false), canLink }),
}));

vi.mock("@/composable/cloud/cloudChat", () => ({
  useCloudChat: () => ({ askAboutLine: vi.fn() }),
}));

vi.mock("@/composable/cloud/cloudConfig", () => ({
  useCloudConfig: () => ({ cloudConfig: ref(null) }),
}));

vi.mock("@/composable/logs/logJump", () => ({
  useLogJump: () => ({ hrefFor: () => "" }),
  logMomentRoute: () => ({ path: "/" }),
}));

vi.mock("@/composable/logs/search", () => ({
  useSearchFilter: () => ({
    isSearching: ref(false),
    resetSearch: vi.fn(),
    searchQueryFilter: ref(""),
    inverseFilter: ref(false),
    showSearch: ref(false),
  }),
}));

vi.mock("vue-i18n", async (importOriginal) => {
  const actual = await importOriginal<typeof import("vue-i18n")>();
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  };
});

vi.mock("vue-router", () => ({
  useRouter: () => ({ push: vi.fn() }),
}));

function mountActions(logEntry: SimpleLogEntry | ComplexLogEntry | GroupedLogEntry) {
  const container = containerFixture({ id: "c1", image: "nginx", name: "app", command: "", host: "host" });
  return mount(LogActions, {
    props: { logEntry, container, menu: true },
    global: {
      stubs: {
        Popover: { template: '<div><slot name="trigger" /><slot /></div>' },
        RouterLink: true,
      },
      mocks: { $t: (key: string) => key },
      provide: {
        [loggingContextKey as symbol]: reactive({
          streamConfig: { stdout: true, stderr: true },
          containers: [container],
          loadingMore: false,
          hasComplexLogs: false,
          levels: new Set(allLevels),
          showContainerName: false,
          showHostname: false,
          namePrefix: "",
          historical: false,
          caughtUp: true,
        }),
      },
    },
  });
}

describe("<LogActions /> copy", () => {
  beforeEach(() => {
    copyMock.mockClear();
  });

  test("decodes server HTML when copying a grouped log entry", async () => {
    const entry = new GroupedLogEntry(
      [
        "\x1b[31mTraceback\x1b[0m (most recent call last):",
        "    File &#34;&lt;stdin&gt;&#34;, line 1, in &lt;module&gt;",
        '    See <a href="https://example.com/x" target="_blank" rel="noopener noreferrer external">https://example.com/x</a> (<mark>error</mark> &amp; retry)',
      ],
      "c1",
      1,
      new Date(),
      "error",
      "stderr",
    );
    const wrapper = mountActions(entry);
    await wrapper.find('button[title="action.copy-log"]').trigger("click");
    expect(copyMock).toHaveBeenCalledWith(
      'Traceback (most recent call last):\n    File "<stdin>", line 1, in <module>\n    See https://example.com/x (error & retry)',
    );
  });

  test("copies raw text without HTML decoding for simple and complex entries", async () => {
    const simple = new SimpleLogEntry("&lt;tag&gt;", "c1", 1, new Date(), "info", "stdout", "\x1b[32m<tag>\x1b[0m");
    await mountActions(simple).find('button[title="action.copy-log"]').trigger("click");
    expect(copyMock).toHaveBeenLastCalledWith("<tag>");

    const complex = new ComplexLogEntry(
      { msg: "&lt;tag&gt;" },
      "c1",
      2,
      new Date(),
      "info",
      "stdout",
      '{"msg":"<tag>"}',
    );
    await mountActions(complex).find('button[title="action.copy-log"]').trigger("click");
    expect(copyMock).toHaveBeenLastCalledWith('{"msg":"<tag>"}');
  });
});

describe("<LogActions /> ask Cloud", () => {
  afterEach(() => {
    canLink.value = false;
    vi.unstubAllGlobals();
  });

  test("says so when linking fails", async () => {
    canLink.value = true;
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response("", { status: 500 })),
    );
    const entry = new SimpleLogEntry("boom", "c1", 1, new Date(), "error", "stderr", "boom");
    await mountActions(entry).find("[data-testid=ask-cloud-log]").trigger("click");
    await flushPromises();
    expect(useToast().toasts.value.map(({ toast }) => toast.message)).toEqual(["error.something-went-wrong"]);
  });
});
