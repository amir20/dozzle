/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { useCloudChat } from "./cloudChat";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", enableCloud: true, hosts: [] },
  withBase: (path: string) => path,
}));

const fetchMock = vi.fn();
const view = { kind: "index" } as never;

function sse(...events: object[]) {
  return new Response(events.map((e) => `data: ${JSON.stringify(e)}\n\n`).join(""));
}

function sentNewThread(call: number) {
  return JSON.parse(fetchMock.mock.calls[call][1].body).newThread;
}

beforeEach(() => {
  fetchMock.mockReset();
  vi.stubGlobal("fetch", fetchMock);
});
afterEach(() => vi.unstubAllGlobals());

describe("useCloudChat", () => {
  test("the first turn after Clear tells cloud to start a new thread", async () => {
    const chat = useCloudChat();
    fetchMock.mockImplementation(() => Promise.resolve(sse({ kind: "done" })));

    await chat.ask("first", view);
    chat.reset();
    await chat.ask("second", view);
    await chat.ask("third", view);

    expect([0, 1, 2].map(sentNewThread)).toEqual([false, true, false]);
  });

  test("a turn that failed after Clear asks again", async () => {
    const chat = useCloudChat();
    chat.reset();
    fetchMock.mockResolvedValueOnce(sse({ kind: "error", code: "unavailable" }));
    fetchMock.mockResolvedValueOnce(sse({ kind: "done" }));

    await chat.ask("first", view);
    await chat.ask("again", view);

    expect([0, 1].map(sentNewThread)).toEqual([true, true]);
  });

  test("Clear while an answer streams still starts a new thread next turn", async () => {
    const chat = useCloudChat();
    fetchMock.mockImplementation(() => Promise.resolve(sse({ kind: "done" })));
    await chat.ask("settle", view);
    fetchMock.mockClear();

    const streaming = chat.ask("first", view);
    chat.reset();
    await streaming;
    await chat.ask("second", view);

    expect([0, 1].map(sentNewThread)).toEqual([false, true]);
  });
});
