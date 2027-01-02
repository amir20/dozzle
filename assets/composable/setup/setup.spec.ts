import { afterEach, describe, expect, test, vi } from "vitest";

vi.mock("@/stores/config", () => ({
  default: { base: "" },
  withBase: (path: string) => path,
}));

import { parse } from "yaml";
import {
  agentComposeSnippet,
  agentImage,
  setupEnvSnippet,
  setupHasPending,
  setupPasswordValid,
  setupShouldAutoOpen,
  setupUpdateTimes,
  setupToggles,
  SetupError,
  useSetup,
  type SetupStatus,
} from "./setup";

function status(overrides: Partial<SetupStatus> = {}): SetupStatus {
  return {
    mode: "server",
    dataPersisted: true,
    authProvider: "none",
    usersFileExists: false,
    enableActions: false,
    enableShell: false,
    locked: { authProvider: false, enableActions: false, enableShell: false },
    pending: {},
    canRestart: true,
    windowOpen: true,
    canWrite: true,
    ...overrides,
  };
}

// bcrypt counts bytes, so a short-looking password can still be too long.
test("setupPasswordValid counts bytes, not characters", () => {
  expect(setupPasswordValid("seven77")).toBe(false);
  expect(setupPasswordValid("correct-horse")).toBe(true);
  expect(setupPasswordValid("é".repeat(36))).toBe(true);
  expect(setupPasswordValid("é".repeat(37))).toBe(false);
});

describe("setupUpdateTimes", () => {
  test("lists every hour", () => {
    const times = setupUpdateTimes("03:00");
    expect(times).toHaveLength(24);
    expect(times[0]).toBe("00:00");
    expect(times[23]).toBe("23:00");
  });

  test("keeps an off-the-hour time from the file", () => {
    const times = setupUpdateTimes("03:30");
    expect(times).toHaveLength(25);
    expect(times.indexOf("03:30")).toBe(4);
  });

  test("ignores garbage", () => {
    expect(setupUpdateTimes("25:99")).toHaveLength(24);
  });
});

describe("pending", () => {
  test("toggles prefer pending values", () => {
    expect(setupToggles(status({ enableActions: false, pending: { enableActions: true } }))).toEqual({
      enableActions: true,
      enableShell: false,
    });
  });

  test("detects pending changes", () => {
    expect(setupHasPending(status())).toBe(false);
    expect(setupHasPending(status({ pending: { enableShell: false } }))).toBe(true);
  });

  test("env snippet lists only pending keys", () => {
    const snippet = setupEnvSnippet(status({ pending: { authProvider: "simple", enableActions: true } }));
    expect(snippet).toContain("DOZZLE_AUTH_PROVIDER: simple");
    expect(snippet).toContain('DOZZLE_ENABLE_ACTIONS: "true"');
    expect(snippet).not.toContain("DOZZLE_ENABLE_SHELL");
  });
});

describe("setupShouldAutoOpen", () => {
  const base = {
    mode: "server",
    authProvider: "none",
    setupSeen: false,
    profile: undefined,
    resume: undefined,
    hideMenu: false,
  };

  test("opens on a fresh server install", () => {
    expect(setupShouldAutoOpen(base)).toBe(true);
  });
  test("does not ambush an existing profile", () => {
    expect(setupShouldAutoOpen({ ...base, profile: { releaseSeen: "v8" } })).toBe(false);
  });
  test("stays closed when disabled by the operator, but still resumes", () => {
    expect(setupShouldAutoOpen({ ...base, disabled: true })).toBe(false);
    expect(setupShouldAutoOpen({ ...base, disabled: true, resume: "restart" })).toBe(true);
  });
  test("stays closed once seen", () => {
    expect(setupShouldAutoOpen({ ...base, setupSeen: true })).toBe(false);
  });
  test("stays closed with auth on unless resuming", () => {
    expect(setupShouldAutoOpen({ ...base, authProvider: "simple" })).toBe(false);
    expect(setupShouldAutoOpen({ ...base, authProvider: "simple", resume: "restart" })).toBe(true);
  });
  test("never opens in swarm, k8s or hideMenu", () => {
    expect(setupShouldAutoOpen({ ...base, mode: "swarm", resume: "restart" })).toBe(false);
    expect(setupShouldAutoOpen({ ...base, mode: "k8s" })).toBe(false);
    expect(setupShouldAutoOpen({ ...base, hideMenu: true, resume: "restart" })).toBe(false);
  });
});

describe("agentComposeSnippet", () => {
  const cert = "-----BEGIN CERTIFICATE-----\nMIIB\nabcd\n-----END CERTIFICATE-----\n";
  const key = "-----BEGIN PRIVATE KEY-----\r\nMIIE\r\n-----END PRIVATE KEY-----";

  test("plain snippet has no environment", () => {
    const doc = parse(agentComposeSnippet("amir20/dozzle:latest"));
    expect(doc.services["dozzle-agent"].environment).toBeUndefined();
    expect(doc.services["dozzle-agent"].ports).toEqual(["7007:7007"]);
  });

  test("private snippet is valid YAML that carries both PEMs intact", () => {
    const env = parse(agentComposeSnippet("amir20/dozzle:latest", { cert, key })).services["dozzle-agent"].environment;
    expect(env.DOZZLE_CERT_PEM).toBe("-----BEGIN CERTIFICATE-----\nMIIB\nabcd\n-----END CERTIFICATE-----\n");
    expect(env.DOZZLE_KEY_PEM).toBe("-----BEGIN PRIVATE KEY-----\nMIIE\n-----END PRIVATE KEY-----\n");
  });
});

describe("agentImage", () => {
  test("follows the image the hub runs", () => {
    expect(agentImage("ghcr.io/amir20/dozzle:v12.0.0", "v12.0.0")).toBe("ghcr.io/amir20/dozzle:v12.0.0");
    expect(agentImage("amir20/dozzle:pr-5258", "pr-5258")).toBe("amir20/dozzle:pr-5258");
  });

  test("falls back to the hub's version, then latest", () => {
    expect(agentImage(undefined, "v12.0.0")).toBe("amir20/dozzle:v12.0.0");
    expect(agentImage("", "pr-5258")).toBe("amir20/dozzle:pr-5258");
    expect(agentImage(undefined, "pr-5258-75b67f0")).toBe("amir20/dozzle:pr-5258");
    expect(agentImage(undefined, "head")).toBe("amir20/dozzle:latest");
    expect(agentImage(undefined, "v12.0.0-beta.1")).toBe("amir20/dozzle:v12.0.0-beta.1");
  });

  test("never hands out an image another machine cannot pull", () => {
    expect(agentImage("sha256:3f2a9c1d4e5b6a7f8091a2b3c4d5e6f7", "v12.0.0")).toBe("amir20/dozzle:v12.0.0");
    expect(agentImage("3f2a9c1d4e5b", "v12.0.0")).toBe("amir20/dozzle:v12.0.0");
    expect(agentImage("dozzle:dev", "head")).toBe("amir20/dozzle:latest");
  });

  test("never hands out an image from the hub's own loopback registry", () => {
    expect(agentImage("localhost:5000/dozzle:dev", "v12.0.0")).toBe("amir20/dozzle:v12.0.0");
    expect(agentImage("localhost/dozzle:dev", "head")).toBe("amir20/dozzle:latest");
    expect(agentImage("127.0.0.1:5000/amir20/dozzle:dev", "v12.0.0")).toBe("amir20/dozzle:v12.0.0");
    expect(agentImage("[::1]:5000/dozzle:dev", "v12.0.0")).toBe("amir20/dozzle:v12.0.0");
    // A registry that merely starts with the word is still a real one.
    expect(agentImage("localhost.example.com/dozzle:v12.0.0", "v12.0.0")).toBe("localhost.example.com/dozzle:v12.0.0");
  });
});

describe("requests", () => {
  afterEach(() => vi.unstubAllGlobals());

  test("an error carries the server's X-Dozzle-Error code", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response("could not connect to agent: refused", {
            status: 502,
            headers: { "X-Dozzle-Error": "unreachable" },
          }),
      ),
    );
    const err = await useSetup()
      .addAgent({ address: "a:7007" })
      .catch((e) => e);
    expect(err).toBeInstanceOf(SetupError);
    expect(err.status).toBe(502);
    expect(err.code).toBe("unreachable");
    expect(err.message).toBe("could not connect to agent: refused");
  });

  test("an error without the header has no code", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response("Forbidden", { status: 403 })),
    );
    const err = await useSetup()
      .removeAgent("a:7007")
      .catch((e) => e);
    expect(err.status).toBe(403);
    expect(err.code).toBeUndefined();
  });

  // Opening the hosts dialog and adding a host each fire their own fetch; the older
  // one answering last must not put back the stale list.
  test("fetchStatus keeps only the newest answer", async () => {
    const resolvers: ((r: Response) => void)[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(() => new Promise<Response>((resolve) => resolvers.push(resolve))),
    );
    const { fetchStatus, status: current, loading } = useSetup();
    const older = fetchStatus();
    const newer = fetchStatus();
    resolvers[1](new Response(JSON.stringify(status({ agents: [] }))));
    await newer;
    expect(current.value?.agents).toEqual([]);
    expect(loading.value).toBe(false);

    resolvers[0](
      new Response(JSON.stringify(status({ agents: [{ endpoint: "old:7007", address: "old:7007", locked: false }] }))),
    );
    await older;
    expect(current.value?.agents).toEqual([]);
  });
});
