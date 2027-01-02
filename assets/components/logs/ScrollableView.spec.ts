/**
 * @vitest-environment jsdom
 */
import { mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { nextTick, reactive } from "vue";
import { loggingContextKey } from "@/composable/logs/logContext";
import ScrollableView from "./ScrollableView.vue";

// jsdom has no layout: the observers are fired by hand over a page `height` tall, scrolled to `y`.
const observers = vi.hoisted(() => ({
  end: undefined as ((entries: { intersectionRatio: number }[]) => void) | undefined,
  resize: undefined as (() => void) | undefined,
}));
vi.mock("@vueuse/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@vueuse/core")>()),
  useIntersectionObserver: (_target: unknown, callback: typeof observers.end) => {
    observers.end = callback;
    return { resume: () => {} };
  },
  useResizeObserver: (_target: unknown, callback: () => void) => (observers.resize = callback),
}));

vi.mock("@/stores/config", () => ({
  default: { base: "", hosts: [] },
  withBase: (path: string) => path,
}));
vi.mock("vue-router", () => ({ useRoute: () => ({ query: {} }), useRouter: () => ({}) }));

const WINDOW = 500;
let y = 0;
let height = 2000;
const end = () => height - y;
const atBottom = () => y === height - WINDOW;

async function scrollTo(to: number) {
  y = to;
  window.dispatchEvent(new Event("scroll"));
  await nextTick();
}
const endSeen = () => observers.end!([{ intersectionRatio: end() <= WINDOW ? 1 : 0 }]);

function open(context = reactive({ loadingMore: false as boolean | "cloud", historical: false, caughtUp: true })) {
  const wrapper = mount(ScrollableView, {
    global: {
      mocks: { $t: (key: string) => key },
      provide: { [loggingContextKey as symbol]: context },
      stubs: { ScrollProgress: true, MobileBackButton: true, LogScrollbar: true },
    },
  });
  // The first look at the end finds a log taller than the window.
  endSeen();
  expect(atBottom()).toBe(true);
  return { wrapper, paused: () => (wrapper.get("button").element as HTMLElement).style.display !== "none" };
}

describe("ScrollableView following the newest line", () => {
  beforeEach(() => {
    y = 0;
    height = 2000;
    vi.stubGlobal("innerHeight", WINDOW);
    Object.defineProperty(window, "scrollY", { configurable: true, get: () => y });
    Object.defineProperty(document.documentElement, "scrollTop", { configurable: true, get: () => y });
    Element.prototype.scrollIntoView = () => void (y = height - WINDOW);
    vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(
      () => ({ top: end(), bottom: end(), left: 0, width: 0, height: 0 }) as DOMRect,
    );
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  test("keeps following when the layout pushes the end away", async () => {
    const { paused } = open();
    height += 300;
    endSeen();
    await nextTick();
    expect(paused()).toBe(false);
    expect(atBottom()).toBe(true);
  });

  test("keeps following when lines wrap anew and the browser moves the view up", async () => {
    const { paused } = open();
    height += 3000;
    y -= 400;
    observers.resize!();
    endSeen();
    await nextTick();
    expect(paused()).toBe(false);
    expect(atBottom()).toBe(true);
  });

  test("stops as soon as the reader scrolls up, and stays where they are", async () => {
    const { paused } = open();
    await scrollTo(y - 10);
    endSeen();
    await nextTick();
    expect(paused()).toBe(true);
    const place = y;
    height += 300;
    observers.resize!();
    endSeen();
    expect(y).toBe(place);
  });

  test("keeps following a log that got shorter and then longer", async () => {
    const { paused } = open();
    height = 1000;
    await scrollTo(height - WINDOW);
    height = 1400;
    endSeen();
    await nextTick();
    expect(paused()).toBe(false);
    expect(atBottom()).toBe(true);
  });

  test("says when a reader is waiting on Dozzle Cloud, not on every quick load", async () => {
    vi.useFakeTimers();
    try {
      const context = reactive({ loadingMore: false as boolean | "cloud", historical: false, caughtUp: true });
      const { wrapper } = open(context);
      const loader = () => wrapper.findComponent({ name: "ScrollProgress" }).attributes();
      await scrollTo(200);
      endSeen();
      context.loadingMore = "cloud";
      await vi.advanceTimersByTimeAsync(200);
      expect(loader()).toMatchObject({ cloud: "true", show: "false" });
      await vi.advanceTimersByTimeAsync(300);
      expect(loader()).toMatchObject({ cloud: "true", show: "true" });
      context.loadingMore = false;
      await nextTick();
      expect(loader().show).toBe("false");
      wrapper.unmount();
    } finally {
      vi.useRealTimers();
    }
  });
});
