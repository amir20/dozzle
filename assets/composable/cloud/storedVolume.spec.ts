/**
 * @vitest-environment jsdom
 */
import { afterEach, expect, test, vi } from "vitest";
import { fetchStoredVolume } from "./storedVolume";

afterEach(() => vi.unstubAllGlobals());

const answer = (body: unknown, ok = true) => {
  const fetch = vi.fn(async (_: string) => ({ ok, status: ok ? 200 : 504, json: async () => body }));
  vi.stubGlobal("fetch", fetch);
  return fetch;
};
const HOUR = 3_600_000;

test("lays the counts out from the oldest line to now, with when each container started", async () => {
  const start = Math.floor(Date.now() / HOUR) * HOUR - 3 * HOUR;
  const bucket = (hours: number, level: string, count: number) => ({ ts: (start + hours * HOUR) * 1e6, level, count });
  answer({
    volume: [bucket(0, "info", 4), bucket(0, "error", 1), bucket(2, "fatal", 2)],
    stepNs: HOUR * 1e6,
    containers: [{ id: "gone", first: (start + 5000) * 1e6 }],
  });
  const stored = await fetchStoredVolume(["now", "gone"]);
  expect(stored!.counts).toEqual({ start: new Date(start), width: HOUR, total: [5, 0, 2, 0], errors: [1, 0, 2, 0] });
  expect(stored!.starts.get("gone")).toBe(start + 5000);
});

test("asks for no more containers than Cloud counts, and has nothing when Cloud has none", async () => {
  const fetch = answer({ volume: [], stepNs: 0, containers: [] });
  expect(await fetchStoredVolume(Array.from({ length: 300 }, (_, i) => `c${i}`))).toBeUndefined();
  expect(fetch.mock.calls[0][0].split(",")).toHaveLength(200);
  answer({}, false);
  await expect(fetchStoredVolume(["a"])).rejects.toThrow("504");
});
