/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { effectScope, ref, shallowRef } from "vue";
import { containerFixture } from "@/testing/containerFixture";
import { useLogHistogram, type HistogramWindow } from "./logHistogram";

vi.mock("@/stores/config", () => ({ __esModule: true, default: { base: "", hosts: [] }, withBase: (p: string) => p }));

const window = { from: new Date("2026-12-30T11:00:00Z"), to: new Date("2026-12-30T12:00:00Z") };
const answers: Record<string, () => Response> = {};
const counts = (total: number[], errors: number[], scannedFrom?: string) => () =>
  new Response(JSON.stringify({ start: window.from.toISOString(), width: 60, total, errors, scannedFrom }));
const fetch = vi.fn(async (url: string, _init?: RequestInit) => answers[/containers\/(\w+)\//.exec(url)![1]]());

beforeEach(() => {
  vi.useFakeTimers();
  fetch.mockClear();
  vi.stubGlobal("fetch", fetch);
});
afterEach(() => vi.useRealTimers());

async function count(...ids: string[]) {
  return countAll(ids.map((id) => containerFixture({ id })));
}

async function countAll(containers: ReturnType<typeof containerFixture>[]) {
  const range = ref<HistogramWindow | undefined>(window);
  const list = shallowRef(containers);
  const result = effectScope().run(() => useLogHistogram(list, range))!;
  await vi.advanceTimersByTimeAsync(200);
  return { ...result, list };
}

describe("useLogHistogram", () => {
  test("adds containers up, and knows a bucket only where every one was counted", async () => {
    answers.a = counts([1, 2, 3], [0, 1, 0]);
    answers.b = counts([10, 0, 5], [0, 0, 5], "2026-12-30T11:01:00Z");
    const { data } = await count("a", "b");
    expect(data.value).toMatchObject({ total: [11, 2, 8], errors: [0, 1, 5] });
    expect(data.value?.scannedFrom).toEqual(new Date("2026-12-30T11:01:00Z"));
  });

  test("counts the rest when one of several is gone", async () => {
    answers.a = counts([1, 2, 3], [0, 1, 0]);
    answers.b = () => new Response("not found", { status: 404 });
    expect((await count("a", "b")).data.value?.total).toEqual([1, 2, 3]);
  });

  test("counts the rest when one of several cannot be read, and fails when none can", async () => {
    answers.a = counts([1, 2, 3], [0, 1, 0]);
    answers.b = () => new Response("no such driver", { status: 500 });
    const some = await count("a", "b");
    expect([some.data.value?.total, some.failed.value]).toEqual([[1, 2, 3], false]);
    vi.spyOn(console, "error").mockImplementationOnce(() => {});
    answers.a = answers.b;
    const none = await count("a", "b");
    expect([none.data.value, none.failed.value]).toEqual([undefined, true]);
  });

  test.each([
    [1, 2],
    [3, 4],
  ])("over %i host(s) asks for %i at a time, so the lines themselves don't wait behind it", async (hosts, limit) => {
    let open = 0;
    let most = 0;
    for (const _ of Array(5))
      fetch.mockImplementationOnce(async () => {
        most = Math.max(most, ++open);
        await new Promise((resolve) => setTimeout(resolve, 10));
        open--;
        return counts([1], [0])();
      });
    const { data } = await countAll(
      ["a", "b", "c", "d", "e"].map((id, i) => containerFixture({ id, host: `h${i % hosts}` })),
    );
    await vi.advanceTimersByTimeAsync(100);
    expect([data.value?.total, most]).toEqual([[5], limit]);
  });

  test("is left out while any host cannot count", async () => {
    answers.a = counts([1], [0]);
    answers.b = () => new Response("", { status: 501 });
    const { data, unsupported, list } = await count("a", "b");
    expect([data.value, unsupported.value]).toEqual([undefined, true]);

    list.value = list.value.slice(0, 1);
    await vi.advanceTimersByTimeAsync(200);
    expect([data.value?.total, unsupported.value]).toEqual([[1], false]);
  });

  test("a late answer for a container that left does not count", async () => {
    answers.a = counts([1], [0]);
    fetch.mockImplementationOnce(
      (_, init) =>
        new Promise((resolve, reject) => {
          init?.signal?.addEventListener("abort", () => reject(new DOMException("", "AbortError")));
          setTimeout(() => resolve(new Response("", { status: 501 })), 100);
        }),
    );
    const { data, unsupported, list } = await count("b");
    list.value = [containerFixture({ id: "a" })];
    await vi.advanceTimersByTimeAsync(300);
    expect([data.value?.total, unsupported.value]).toEqual([[1], false]);
  });

  test("a new list of the same containers asks nothing", async () => {
    answers.a = counts([1], [0]);
    const { list } = await count("a");
    list.value = [...list.value];
    await vi.advanceTimersByTimeAsync(200);
    expect(fetch).toHaveBeenCalledTimes(1);
  });
});
