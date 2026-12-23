/** @vitest-environment jsdom */
import { beforeEach, describe, expect, test, vi } from "vitest";
import { nextTick } from "vue";

const config = vi.hoisted(() => ({
  mode: "swarm",
  user: { username: "amy" },
  profile: { releaseSeen: "old", savedAt: { releaseSeen: 1 } },
}));
vi.mock("@/stores/config", () => ({ __esModule: true, default: config, withBase: (path: string) => path }));
const fetchMock = vi.fn((_url: string, _init: { body: string }) => Promise.resolve());
vi.stubGlobal("fetch", fetchMock);

const { useProfileStorage } = await import("./profileStorage");
const load = () => useProfileStorage("releaseSeen", "");

describe("useProfileStorage", () => {
  beforeEach(async () => {
    localStorage.clear();
    config.mode = "swarm";
    config.user = { username: "amy" };
    config.profile = { releaseSeen: "old", savedAt: { releaseSeen: 1 } };
    const storage = load();
    expect(storage.value).toBe("old");
    storage.value = "changed here";
    await nextTick();
  });

  test("a swarm node with an older copy does not undo a change", () => {
    expect(load().value).toBe("changed here");
  });

  test("a change made later in another browser is taken", () => {
    const { savedAt } = JSON.parse(fetchMock.mock.lastCall![1].body);
    config.profile = { releaseSeen: "changed there", savedAt: { releaseSeen: savedAt.releaseSeen + 1 } };
    expect(load().value).toBe("changed there");
  });

  test("another user on this browser gets their own", () => {
    config.user = { username: "ben" };
    expect(load().value).toBe("old");
  });

  test("still loads and saves when storage is blocked", async () => {
    const block = () => {
      throw new DOMException("blocked", "SecurityError");
    };
    const blocked = [
      vi.spyOn(Storage.prototype, "getItem").mockImplementation(block),
      vi.spyOn(Storage.prototype, "setItem").mockImplementation(block),
    ];
    vi.spyOn(console, "error").mockImplementation(() => {});
    config.user = { username: "ben" };
    const storage = load();
    expect(storage.value).toBe("old");
    fetchMock.mockClear();
    storage.value = "new";
    await nextTick();
    expect(fetchMock).toHaveBeenCalledOnce();
    blocked.forEach((b) => b.mockRestore());
  });

  test("outside a swarm the server always wins", () => {
    config.mode = "server";
    expect(load().value).toBe("old");
  });
});
