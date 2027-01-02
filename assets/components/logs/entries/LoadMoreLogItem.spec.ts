/**
 * @vitest-environment jsdom
 */
import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, test, vi } from "vitest";
import { nextTick, reactive } from "vue";
import LoadMoreLogItem from "./LoadMoreLogItem.vue";
import { LoadMoreLogEntry } from "@/models/LogEntry";
import { scrollContextKey } from "@/composable/logs/scrollContext";

// jsdom has no IntersectionObserver and no layout: the observer's callback is
// fired by hand, and positions come from the stubs below.
let observed: ((entries: { intersectionRatio: number }[]) => unknown) | undefined;
vi.mock("@vueuse/core", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@vueuse/core")>()),
  useIntersectionObserver: (_target: unknown, callback: typeof observed) => {
    observed = callback;
    return { stop: () => {} };
  },
}));

const rect = (top: number, height = 20) => ({ top, bottom: top + height, height }) as DOMRect;

// A scroller 500px tall holding the loader's row and the row under it, the one
// the reader sees at the top.
function setup(loader: (entry: LoadMoreLogEntry) => Promise<boolean | "start" | void>, paused = true) {
  const scroller = document.createElement("main");
  scroller.setAttribute("data-scrolling", "");
  const list = document.createElement("ul");
  const loaderRow = document.createElement("li");
  const anchor = document.createElement("li");
  list.append(loaderRow, anchor);
  scroller.append(list);
  document.body.append(scroller);

  const layout = { scrollTop: 0, scrollHeight: 1000, anchorTop: 10, loaderTop: 0 };
  Object.defineProperty(scroller, "scrollTop", {
    get: () => layout.scrollTop,
    set: (v: number) => (layout.scrollTop = v),
  });
  Object.defineProperty(scroller, "scrollHeight", { get: () => layout.scrollHeight });
  scroller.getBoundingClientRect = () => rect(0, 500);
  anchor.getBoundingClientRect = () => rect(layout.anchorTop);

  const entry = new LoadMoreLogEntry(new Date(), loader);
  const wrapper = mount(LoadMoreLogItem, {
    props: { logEntry: entry },
    attachTo: loaderRow,
    global: {
      stubs: { RouterLink: { template: "<a><slot /></a>" } },
      mocks: { $t: (key: string) => key },
      provide: { [scrollContextKey as symbol]: reactive({ paused }) },
    },
  });
  wrapper.element.getBoundingClientRect = () => rect(layout.loaderTop, 1);
  return { layout, wrapper, scroller, anchor, entry };
}

async function fire() {
  await observed!([{ intersectionRatio: 1 }]);
  await flushPromises();
  await nextTick();
}

afterEach(() => {
  document.body.innerHTML = "";
  observed = undefined;
});

describe("LoadMoreLogItem scroll position", () => {
  test("loads before the reader gets to where a container is still missing, once per line", async () => {
    const loads = vi.fn(async () => false);
    const { layout, scroller, anchor, entry } = setup(loads);
    layout.loaderTop = -5000; // other containers go back further
    anchor.id = "7";
    entry.wholeFrom = () => 7;
    const scrolled = async () => {
      scroller.dispatchEvent(new Event("scroll"));
      await new Promise((r) => setTimeout(r, 120));
    };
    layout.anchorTop = -2500; // five screens up
    await scrolled();
    expect(loads).not.toHaveBeenCalled();
    layout.anchorTop = -1500;
    await scrolled();
    await scrolled();
    expect(loads).toHaveBeenCalledTimes(1);
  });

  test("leaves that alone while the log follows along at the bottom", async () => {
    const loads = vi.fn(async () => false);
    const { layout, scroller, anchor, entry } = setup(loads, false);
    layout.loaderTop = -5000;
    anchor.id = "7";
    entry.wholeFrom = () => 7;
    layout.anchorTop = -700;
    scroller.dispatchEvent(new Event("scroll"));
    await new Promise((r) => setTimeout(r, 120));
    expect(loads).not.toHaveBeenCalled();
  });

  test("does not take back what the reader scrolled while the lines were on their way", async () => {
    const { layout } = setup(async (entry) => {
      layout.anchorTop += 120; // the reader went on up meanwhile
      entry.beforeInsert?.();
      layout.anchorTop += 300;
      layout.loaderTop = -2000;
    });
    await fire();
    expect(layout.scrollTop).toBe(300);
  });

  test("does not pull the reader back after a load that brought nothing", async () => {
    const { layout } = setup(async () => {
      layout.anchorTop -= 120; // the reader went down meanwhile
      return false;
    });
    await fire();
    expect(layout.scrollTop).toBe(0);
  });

  test("leaves the place to a browser that keeps it, except at the very top", async () => {
    vi.stubGlobal("CSS", { supports: (rule: string) => rule === "overflow-anchor" });
    const added = (scrollTop: number) => {
      const row = setup(async (entry) => {
        entry.beforeInsert?.();
        row.layout.anchorTop += 300;
        row.layout.loaderTop = -2000;
      });
      row.layout.scrollTop = scrollTop;
      return row.layout;
    };
    const below = added(700);
    await fire();
    expect(below.scrollTop).toBe(700);
    const top = added(0);
    await fire();
    expect(top.scrollTop).toBe(300);
    vi.unstubAllGlobals();
  });

  test("lets a swipe end before lines go in, where the view has to be moved by hand", async () => {
    vi.useFakeTimers();
    let inserted = false;
    const { scroller } = setup(async (entry) => {
      await entry.whenStill?.();
      inserted = true;
    });
    const wait = (ms: number) => vi.advanceTimersByTimeAsync(ms);
    const touch = (type: string, fingers: number) =>
      scroller.dispatchEvent(Object.assign(new Event(type, { bubbles: true }), { touches: Array(fingers) }));
    touch("touchstart", 1);
    observed!([{ intersectionRatio: 1 }]);
    await wait(500);
    touch("touchend", 0);
    for (let i = 0; i < 5; i++) {
      scroller.dispatchEvent(new Event("scroll")); // still gliding
      await wait(100);
      expect(inserted).toBe(false);
    }
    await wait(200);
    expect(inserted).toBe(true);
    vi.useRealTimers();
  });

  test("moves by the lines added above the reader, not the ones streamed in below", async () => {
    const { layout } = setup(async (entry) => {
      entry.beforeInsert?.();
      layout.scrollHeight += 300; // older lines above the reader
      layout.anchorTop += 300;
      layout.scrollHeight += 200; // live lines appended at the bottom meanwhile
      layout.loaderTop = -310; // the restore below takes the row out of view
    });
    await fire();
    expect(layout.scrollTop).toBe(300);
  });

  test("leaves a log that is followed live at its newest line", async () => {
    const { layout } = setup(async (entry) => {
      entry.beforeInsert?.();
      layout.anchorTop += 300;
      layout.scrollTop = 800; // the view went to the end as the lines went in
      layout.loaderTop = -2000;
    }, false);
    await fire();
    expect(layout.scrollTop).toBe(800);
  });

  test("holds the first row in view, not one above it that older lines went in under", async () => {
    const { layout, anchor } = setup(async (entry) => {
      entry.beforeInsert?.();
      readingTop += 300; // older lines merged in between the two rows
      layout.loaderTop = -2000;
    });
    let readingTop = 10;
    layout.anchorTop = -700;
    const reading = document.createElement("li");
    reading.getBoundingClientRect = () => rect(readingTop);
    anchor.after(reading);
    await fire();
    expect(layout.scrollTop).toBe(300);
  });

  test("follows the reader's row when folding redraws it as a new element", async () => {
    const { layout, anchor } = setup(async (entry) => {
      entry.beforeInsert?.();
      // Older repeats joined the top run: same line id, new element, 300px lower.
      const redrawn = document.createElement("li");
      redrawn.id = anchor.id;
      redrawn.getBoundingClientRect = () => rect(310);
      anchor.replaceWith(redrawn);
      layout.scrollHeight += 300;
      layout.loaderTop = -310;
    });
    anchor.id = "42";
    await fire();
    expect(layout.scrollTop).toBe(300);
  });

  test("stays put when the older lines merged in below the view", async () => {
    const { layout } = setup(async () => {
      layout.scrollHeight += 500;
    });
    await fire();
    expect(layout.scrollTop).toBe(0);
  });

  test("stays put when the load merged nothing or failed while lines streamed in", async () => {
    const quiet = setup(async () => {
      quiet.layout.scrollHeight += 500;
    });
    await fire();
    expect(quiet.layout.scrollTop).toBe(0);

    document.body.innerHTML = "";
    const failed = setup(async () => {
      failed.layout.scrollHeight += 500;
      throw new Error("offline");
    });
    vi.spyOn(console, "error").mockImplementation(() => {});
    await fire();
    expect(failed.layout.scrollTop).toBe(0);
  });

  test("leaves a window that replaced this one alone", async () => {
    const { layout, wrapper, anchor } = setup(async () => {
      layout.scrollHeight += 800;
      wrapper.unmount();
      anchor.remove();
    });
    await fire();
    expect(layout.scrollTop).toBe(0);
  });

  test("holds the place on the last page, where the start edge replaces this row", async () => {
    const { layout, wrapper } = setup(async (entry) => {
      entry.beforeInsert?.();
      layout.scrollHeight += 300;
      layout.anchorTop += 300;
      wrapper.unmount();
      return true;
    });
    await fire();
    expect(layout.scrollTop).toBe(300);
  });
});

describe("LoadMoreLogItem while it stays in view", () => {
  test("loads again after a load that got somewhere left the row on screen", async () => {
    const loader = vi.fn<(entry: LoadMoreLogEntry) => Promise<boolean>>();
    loader
      .mockImplementationOnce(async () => {
        anchor.before(document.createElement("li")); // an older line, merged in below the view
        return true;
      })
      .mockResolvedValueOnce(false);
    const { anchor } = setup(loader);
    await fire();
    expect(loader).toHaveBeenCalledTimes(2);
  });

  test("loads again after a load that only found a container's start", async () => {
    const loader = vi.fn<(entry: LoadMoreLogEntry) => Promise<boolean | "start">>();
    loader.mockResolvedValueOnce("start").mockResolvedValueOnce(false);
    setup(loader);
    await fire();
    expect(loader).toHaveBeenCalledTimes(2);
  });

  test("stops when the older lines only folded into the top run", async () => {
    // Every page is more of the same line, so it adds to the ×N and no row.
    const loader = vi.fn(async () => true);
    setup(loader);
    await fire();
    expect(loader).toHaveBeenCalledTimes(1);
  });

  test("stops once a load got nowhere", async () => {
    const loader = vi.fn(async () => false);
    setup(loader);
    await fire();
    expect(loader).toHaveBeenCalledTimes(1);
  });

  test("does not load again once the row left the view", async () => {
    const loader = vi.fn(async () => {
      layout.loaderTop = -400;
      return true;
    });
    const { layout } = setup(loader);
    await fire();
    expect(loader).toHaveBeenCalledTimes(1);
  });
});

describe("LoadMoreLogItem past the oldest container still here", () => {
  test("says the lines come from Dozzle Cloud while they load, and stops once they are in", async () => {
    let done = (_: boolean) => {};
    const { wrapper, layout } = setup((entry) => {
      entry.past = "cloud";
      return new Promise((resolve) => (done = resolve));
    });
    const firing = fire();
    await nextTick();
    expect(wrapper.find("[data-testid=loading-from-cloud]").exists()).toBe(true);
    layout.loaderTop = -310;
    done(true);
    await firing;
    expect(wrapper.find("[data-testid=loading-from-cloud]").exists()).toBe(false);
  });

  test("offers Dozzle Cloud, and keeps offering, when it could have kept them", async () => {
    const { wrapper } = setup(async (entry) => {
      entry.past = "offer";
      return false;
    });
    expect(wrapper.find("[data-testid=cloud-offer]").exists()).toBe(false);
    await fire();
    expect(wrapper.find("[data-testid=cloud-offer]").exists()).toBe(true);
  });

  test.each(["failed", "stopped"] as const)("can be asked again where it %s, without scrolling", async (how) => {
    const loader = vi.fn(async (entry: LoadMoreLogEntry) => {
      entry.past = how;
      return false;
    });
    useCloudConfig().cloudConfig.value = { linked: true } as never;
    const { wrapper } = setup(loader);
    await fire();
    expect(wrapper.find("[data-testid=load-again]").text().includes("load-failed")).toBe(how === "failed");
    // Neither a scroll past it nor the row coming back on screen asks by itself.
    await fire();
    expect(loader).toHaveBeenCalledTimes(1);
    await wrapper.find("button").trigger("click");
    expect(loader).toHaveBeenCalledTimes(2);
  });

  test("drawn twice, it still loads once at a time", async () => {
    let done = (_: boolean) => {};
    const loader = vi.fn(() => new Promise<boolean>((resolve) => (done = resolve)));
    const entry = new LoadMoreLogEntry(new Date(), loader);
    const loads = [entry.loadMore(), entry.loadMore()];
    expect(loader).toHaveBeenCalledOnce();
    done(true);
    expect(await Promise.all(loads)).toEqual([true, true]);
    void entry.loadMore();
    expect(loader).toHaveBeenCalledTimes(2);
  });

  test("says what failed, with or without Dozzle Cloud", async () => {
    useCloudConfig().cloudConfig.value = null;
    const { wrapper } = setup(async (entry) => {
      entry.past = "failed";
    });
    await fire();
    expect(wrapper.find("[data-testid=load-again]").text()).toBe("removed-container.load-failedbutton.retry");
  });
});
