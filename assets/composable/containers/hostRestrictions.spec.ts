import { beforeEach, describe, expect, test, vi } from "vitest";

const config = vi.hoisted(() => ({
  enableShell: true,
  shellHostAllowed: true,
  enableActions: true,
  enableUpdates: true,
  actionLabels: undefined as string[] | undefined,
}));
vi.mock("@/stores/config", () => ({ __esModule: true, default: config }));
vi.stubGlobal("config", config);
const useHosts = () => ({ hosts: { value: { off: { shellDisabled: true }, locked: { actionsDisabled: true } } } });
vi.mock("@/stores/hosts", () => ({ useHosts }));
vi.stubGlobal("useHosts", useHosts);

const { shellAllowedOn, actionsAllowedFor, updatesAllowedFor } = await import("./hostRestrictions");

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

describe("actionsAllowedFor and updatesAllowedFor", () => {
  beforeEach(() => {
    config.enableActions = true;
    config.enableUpdates = true;
    config.actionLabels = ["project=a"];
  });

  test("only inside action_filters", () => {
    expect(actionsAllowedFor({ host: "localhost", labels: { project: "a" } })).toBe(true);
    expect(actionsAllowedFor({ host: "localhost", labels: { project: "b" } })).toBe(false);
    expect(updatesAllowedFor({ host: "localhost", labels: { project: "a" } })).toBe(true);
    expect(updatesAllowedFor({ host: "localhost", labels: { project: "b" } })).toBe(false);
  });

  test("the role and the agent still decide first", () => {
    const a = { host: "localhost", labels: { project: "a" } };
    expect(actionsAllowedFor({ ...a, host: "locked" })).toBe(false);
    config.enableActions = false;
    config.enableUpdates = false;
    expect(actionsAllowedFor(a)).toBe(false);
    expect(updatesAllowedFor(a)).toBe(false);
  });
});
