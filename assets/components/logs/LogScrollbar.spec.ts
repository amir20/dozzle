/**
 * @vitest-environment jsdom
 */
import { enableAutoUnmount, mount } from "@vue/test-utils";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { nextTick, ref } from "vue";
import { loggingContextKey } from "@/composable/logs/logContext";
import LogScrollbar from "./LogScrollbar.vue";

// jsdom has no layout: a page of 5000px in a window of 1004, which leaves the track 1000.
let resized = () => {};
vi.mock("@vueuse/core", async (original) => ({
  ...(await original<object>()),
  useResizeObserver: (_: unknown, callback: () => void) => (resized = callback),
}));

let y = 0;
let pageHeight = 5020;
const scrollTo = vi.fn(({ top }: { top: number }) => void (y = top));

function render(errors: number[] = [], historical = false) {
  const content = document.createElement("ul");
  for (const at of errors) {
    const row = document.createElement("li");
    row.dataset.logLevel = "error";
    row.getBoundingClientRect = () => ({ top: at - y }) as DOMRect;
    content.append(row);
  }
  const wrapper = mount(LogScrollbar, {
    props: { content, moving: false, top: 0, right: 800 },
    global: {
      mocks: { $t: (key: string) => key },
      provide: {
        [scrollContextKey as symbol]: { visible: ref({ from: new Date(), to: new Date() }), paused: ref(!historical) },
        [loggingContextKey as symbol]: { historical: ref(historical) },
      },
    },
  });
  resized();
  const track = wrapper.find<HTMLElement>("[data-testid=log-scrollbar]");
  track.element.setPointerCapture = () => {};
  return {
    content,
    track,
    time: () => wrapper.find("[data-testid=log-scrollbar-time]").text(),
    pointer: async (type: string, clientY: number) => {
      track.element.dispatchEvent(Object.assign(new MouseEvent(type, { clientY, bubbles: true }), { pointerId: 1 }));
      await nextTick();
    },
    thumb: () => {
      const { top, height } = wrapper.find<HTMLElement>("[data-testid=log-scrollbar-thumb]").element.style;
      return [parseFloat(top), parseFloat(height)].map(Math.round);
    },
    marks: () =>
      wrapper.findAll<HTMLElement>("[data-testid=log-scrollbar-mark]").map((m) => parseFloat(m.element.style.top)),
  };
}

enableAutoUnmount(afterEach);
beforeEach(() => {
  y = 0;
  pageHeight = 5020;
  scrollTo.mockClear();
  vi.stubGlobal("scrollTo", scrollTo);
  Object.defineProperty(window, "innerHeight", { value: 1004, configurable: true });
  Object.defineProperty(window, "scrollY", { configurable: true, get: () => y });
  Object.defineProperty(document.documentElement, "scrollHeight", { configurable: true, get: () => pageHeight });
});

test("is as big as the share of the page on screen, and never too small to hold", async () => {
  const { thumb } = render();
  await nextTick();
  expect(thumb()).toEqual([0, 200]);
  pageHeight = 200_000;
  resized();
  await nextTick();
  expect(thumb()).toEqual([0, 40]);
});

test("dragging it scrolls the page along, from where it was held", async () => {
  const { pointer, thumb } = render();
  await nextTick();
  await pointer("pointerdown", 50);
  expect(scrollTo).not.toHaveBeenCalled();
  await pointer("pointermove", 450);
  // 400 of the 800px it can move, over the 4016px the page can.
  expect(y).toBe(2008);
  expect(thumb()).toEqual([400, 200]);
});

test("pressing beside it brings it there", async () => {
  const { pointer } = render();
  await nextTick();
  await pointer("pointerdown", 999);
  expect(y).toBe(4016);
});

test("marks the errors on the page, once where they are close", async () => {
  const { marks } = render([2510, 2512, 4518]);
  await nextTick();
  expect(marks()).toEqual([496, 896]);
});

test("is gone when the lines fit", async () => {
  pageHeight = 1004;
  const { track } = render();
  await nextTick();
  expect(track.element.style.display).toBe("none");
});

test("the marks follow lines that come and go in a log that stays as tall", async () => {
  const { content, marks } = render([1000]);
  await nextTick();
  const [before] = marks();
  content.firstElementChild!.getBoundingClientRect = () => ({ top: 500 }) as DOMRect;
  content.append(document.createElement("li"));
  await vi.waitFor(() => expect(marks()[0]).toBeLessThan(before));
});

test("names the time in a log that is over, where nothing is live", async () => {
  const { pointer, time } = render([], true);
  await nextTick();
  await pointer("pointerdown", 50);
  expect(time()).not.toContain("live");
});
