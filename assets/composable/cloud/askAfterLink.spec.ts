/**
 * @vitest-environment jsdom
 */
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

const { startCloudLink } = vi.hoisted(() => ({ startCloudLink: vi.fn() }));
vi.mock("@/composable/cloud/cloudLink", async (original) => ({ ...(await original<object>()), startCloudLink }));
vi.mock("@/stores/config", () => ({ __esModule: true, default: { base: "" }, withBase: (p: string) => p }));

import { linkToAlert, linkToAsk, takeLinkAlert, takeLinkQuestion } from "./askAfterLink";

const asked = { container: { id: "c1", name: "db", host: "local" }, question: "Why?" };

beforeEach(() => {
  sessionStorage.clear();
  startCloudLink.mockReset();
});
afterEach(() => vi.useRealTimers());

describe("askAfterLink", () => {
  test("keeps the question through the link and hands it back once", async () => {
    await linkToAsk("crash", asked);
    expect(startCloudLink).toHaveBeenCalledWith("crash", true);
    expect(takeLinkQuestion()).toEqual(asked);
    expect(takeLinkQuestion()).toBeUndefined();
  });

  test("keeps a half-written alert, and only the last thing asked for", async () => {
    const draft = { name: "db: boom", logExpression: 'message contains "boom"' };
    await linkToAsk("log", asked);
    await linkToAlert(draft);
    expect(startCloudLink).toHaveBeenLastCalledWith("notifications", true);
    expect(takeLinkQuestion()).toBeUndefined();
    expect(takeLinkAlert()).toEqual(draft);
    expect(takeLinkAlert()).toBeUndefined();
  });

  test("drops a question from a link given up on", async () => {
    vi.useFakeTimers();
    await linkToAsk("log", asked);
    vi.advanceTimersByTime(31 * 60 * 1000);
    expect(takeLinkQuestion()).toBeUndefined();
  });

  test.each([
    ["question", () => linkToAsk("crash", asked), takeLinkQuestion],
    ["alert", () => linkToAlert({ name: "db: boom" }), takeLinkAlert],
  ])("linking from another button drops an earlier %s", async (_, start, taken) => {
    await start();
    const { startCloudLink: real } =
      await vi.importActual<typeof import("@/composable/cloud/cloudLink")>("@/composable/cloud/cloudLink");
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response("", { status: 500 })),
    );
    await expect(real("notifications")).rejects.toThrow();
    vi.unstubAllGlobals();
    expect(taken()).toBeUndefined();
  });

  test("a link that never started leaves no question behind", async () => {
    startCloudLink.mockRejectedValue(new Error("500"));
    await expect(linkToAsk("crash", asked)).rejects.toThrow("500");
    expect(takeLinkQuestion()).toBeUndefined();
  });
});
