/**
 * @vitest-environment jsdom
 */
import { mount } from "@vue/test-utils";
import { beforeEach, expect, test, vi } from "vitest";
import { nextTick, ref } from "vue";
import { showLogVolume } from "@/stores/settings";
import LogScrollbar from "./LogScrollbar.vue";

const goTo = vi.fn();
vi.mock("vue-router", async (original) => ({ ...(await original<object>()), useRoute: () => ({ query: {} }) }));
vi.mock("@/composable/logs/logJump", async (original) => ({
  ...(await original<object>()),
  useGoToMoment: () => goTo,
}));

vi.mock("@/composable/ui/media", async (original) => ({ ...(await original<object>()), fitsVolumeStrip: ref(true) }));

const at = (minutes: number) => new Date(Date.UTC(2026, 11, 30, 12, 0) + minutes * 60_000);
// 100 lines a minute for ten minutes.
const volume = { start: at(0), width: 60_000, total: Array(10).fill(100), errors: Array(10).fill(0) };

function render(from: number, to: number, paused = true, shown = {}) {
  Object.defineProperty(window, "innerHeight", { value: 1004, configurable: true });
  const visible = ref({ from: at(from), to: at(to) });
  const wrapper = mount(LogScrollbar, {
    props: { volume, now: at(10), deploys: [], moving: false, top: 0, right: 800, ...shown },
    global: {
      mocks: { $t: (key: string) => key },
      provide: { [scrollContextKey as symbol]: { visible, paused: ref(paused) } },
    },
  });
  const track = wrapper.find<HTMLElement>("[data-testid=log-scrollbar]");
  track.element.setPointerCapture = () => {};
  const pointer = (type: string, clientY: number) =>
    track.element.dispatchEvent(Object.assign(new MouseEvent(type, { clientY, bubbles: true }), { pointerId: 1 }));
  const thumb = () => {
    const { top, height } = wrapper.find<HTMLElement>("[data-testid=log-scrollbar-thumb]").element.style;
    return [parseFloat(top), parseFloat(height)].map(Math.round);
  };
  const marks = () =>
    wrapper
      .findAll<HTMLElement>("[data-testid=log-scrollbar-mark]")
      .map((mark) => [mark.classes().find((c) => /^bg-/.test(c)), parseFloat(mark.element.style.top)]);
  return { visible, pointer, thumb, marks };
}

beforeEach(() => {
  goTo.mockClear();
  showLogVolume.value = true;
});

test("sits where the lines on screen are in the whole log", async () => {
  const { thumb, visible } = render(4, 5);
  expect(thumb()).toEqual([400, 100]);
  visible.value = { from: at(0), to: at(1) };
  await nextTick();
  expect(thumb()).toEqual([0, 100]);
});

test("stays at the end while the log is followed", () => {
  expect(render(8, 9, false).thumb()).toEqual([900, 100]);
});

test("dragging it opens the log on the moment it was let go at", async () => {
  const { pointer, thumb } = render(4, 5);
  pointer("pointerdown", 450);
  pointer("pointermove", 250);
  await nextTick();
  expect(thumb()).toEqual([200, 100]);
  expect(goTo).not.toHaveBeenCalled();
  pointer("pointerup", 250);
  expect(goTo).toHaveBeenCalledExactlyOnceWith(at(2));
});

test("dragging it to the end goes live", () => {
  const { pointer } = render(4, 5);
  pointer("pointerdown", 450);
  pointer("pointermove", 990);
  pointer("pointerup", 990);
  expect(goTo).toHaveBeenCalledExactlyOnceWith(undefined);
});

test("a press that moves nothing leaves the log where it is", () => {
  const { pointer } = render(4, 5);
  pointer("pointerdown", 450);
  pointer("pointerup", 450);
  expect(goTo).not.toHaveBeenCalled();
});

test("marks a burst of errors, and the updates only without the volume strip, once each", () => {
  const errors = [1, 1, 1, 1, 90, 1, 1, 1, 1, 1];
  const deploys = [at(-5), at(1.98), at(2)].map((date) => ({ at: +date }));
  const marks = () => render(4, 5, true, { volume: { ...volume, errors }, deploys }).marks();
  expect(marks()).toEqual([["bg-error", 448]]);
  showLogVolume.value = false;
  expect(marks()).toEqual([
    ["bg-error", 448],
    ["bg-info", 196],
  ]);
});

test("an app that always logs errors has no marks", () => {
  expect(render(4, 5, true, { volume: { ...volume, errors: Array(10).fill(40) } }).marks()).toEqual([]);
});
