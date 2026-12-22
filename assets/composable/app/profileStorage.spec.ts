/** @vitest-environment jsdom */
import { beforeEach, describe, expect, test, vi } from "vitest";

const config = vi.hoisted(() => ({ mode: "swarm", profile: { visibleKeys: undefined, releaseSeen: "from-server" } }));
vi.mock("@/stores/config", () => ({ __esModule: true, default: config, withBase: (path: string) => path }));

const { useProfileStorage } = await import("./profileStorage");

describe("useProfileStorage", () => {
  beforeEach(() => localStorage.clear());

  test("swarm keeps this browser's value over another node's older copy", () => {
    localStorage.setItem("DOZZLE_RELEASESEEN", "from-browser");
    config.mode = "swarm";
    expect(useProfileStorage("releaseSeen", "").value).toBe("from-browser");
  });

  test("swarm takes the server's value in a new browser", () => {
    config.mode = "swarm";
    expect(useProfileStorage("releaseSeen", "").value).toBe("from-server");
  });

  test("server mode always takes the server's value", () => {
    localStorage.setItem("DOZZLE_RELEASESEEN", "from-browser");
    config.mode = "server";
    expect(useProfileStorage("releaseSeen", "").value).toBe("from-server");
  });
});
