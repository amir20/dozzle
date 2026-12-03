import { beforeEach, describe, expect, test, vi } from "vitest";

const config = vi.hoisted(() => ({ enableShell: true, shellHostAllowed: true }));
vi.mock("@/stores/config", () => ({ __esModule: true, default: config }));
vi.stubGlobal("config", config);
const useHosts = () => ({ hosts: { value: { off: { shellDisabled: true } } } });
vi.mock("@/stores/hosts", () => ({ useHosts }));
vi.stubGlobal("useHosts", useHosts);

const { shellAllowedOn } = await import("./hostRestrictions");

describe("shellAllowedOn", () => {
  beforeEach(() => {
    config.enableShell = true;
    config.shellHostAllowed = true;
  });

  test("allowed when enabled and the server answers on this host", () => {
    expect(shellAllowedOn("localhost")).toBe(true);
  });

  test("hidden when the server refuses the shell on this hostname", () => {
    config.shellHostAllowed = false;
    expect(shellAllowedOn("localhost")).toBe(false);
  });

  test("hidden when shell is off or the agent disables it", () => {
    expect(shellAllowedOn("off")).toBe(false);
    config.enableShell = false;
    expect(shellAllowedOn("localhost")).toBe(false);
  });
});
