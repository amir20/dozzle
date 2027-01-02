import { afterEach, expect, test, vi } from "vitest";
import { readCloud } from "./readCloud";

vi.mock("@/stores/config", () => ({ default: { base: "" }, withBase: (path: string) => path }));
afterEach(() => vi.unstubAllGlobals());

function answers(...all: (number | Error)[]) {
  const fetch = vi.fn(async () => {
    const next = all.shift()!;
    if (next instanceof Error) throw next;
    return new Response(null, { status: next });
  });
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

test.each([504, 502, new TypeError("Load failed")])("asks once more after %s", async (first) => {
  const fetch = answers(first, 200);
  expect((await readCloud("/x")).status).toBe(200);
  expect(fetch).toHaveBeenCalledTimes(2);
});

test("gives up after the second try, and never repeats an answer that stands", async () => {
  answers(504, 504, 200);
  expect((await readCloud("/x")).status).toBe(504);
  const fetch = answers(400);
  expect((await readCloud("/x")).status).toBe(400);
  expect(fetch).toHaveBeenCalledOnce();
});

test("does not ask again for a page that was left", async () => {
  const left = new AbortController();
  left.abort();
  const fetch = answers(new DOMException("", "AbortError"), 200);
  await expect(readCloud("/x", left.signal)).rejects.toThrow();
  expect(fetch).toHaveBeenCalledOnce();
});
