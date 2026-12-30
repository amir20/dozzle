/** @vitest-environment jsdom */
import { createPinia, setActivePinia } from "pinia";
import { describe, expect, test, vi } from "vitest";

import { Container } from "@/models/Container";
import { ComplexLogEntry, GroupedLogEntry, SimpleLogEntry } from "@/models/LogEntry";
import { alertForError, alertTargetFor, useAlertForm } from "./alertForm";

vi.mock("@/stores/config", () => ({
  __esModule: true,
  default: { base: "", hosts: [{ name: "localhost", id: "localhost" }] },
  withBase: (path: string) => path,
}));

describe("alertTargetFor", () => {
  test("keys a k8s pod on its workload so the next CronJob run matches", () => {
    const target = alertTargetFor({
      name: "hello-29824580-tznrr/hello",
      labels: {
        "@k8s.namespace": "default",
        "@k8s.workload.kind": "CronJob",
        "@k8s.workload.name": "hello",
      },
    });

    expect(target).toEqual({
      name: "CronJob/hello",
      expression:
        'labels["@k8s.namespace"] == "default" && labels["@k8s.workload.kind"] == "CronJob" && labels["@k8s.workload.name"] == "hello" && name endsWith "/hello"',
    });
  });

  test("matches a pod's custom name whole", () => {
    const labels = { "@k8s.namespace": "shop", "@k8s.workload.kind": "StatefulSet", "@k8s.workload.name": "db" };
    expect(alertTargetFor({ name: "Main DB", labels }).expression).toContain('name == "Main DB"');
  });

  test("keys a Swarm task on its service", () => {
    const target = alertTargetFor({
      name: "web_api.1.x7f3k2",
      labels: { "com.docker.swarm.service.name": "web_api" },
    });

    expect(target).toEqual({ name: "web_api", expression: 'labels["com.docker.swarm.service.name"] == "web_api"' });
  });

  test("keeps the container name for everything else", () => {
    expect(alertTargetFor({ name: "nginx", labels: {} })).toEqual({
      name: "nginx",
      expression: 'name contains "nginx"',
    });
  });
});

describe("alertForError", () => {
  const container = { name: "api", labels: {} };
  const at = new Date(1);

  test.each([
    [
      "a plain line, raw and without its changing parts",
      new SimpleLogEntry("x", "c", 1, at, "error", "stdout", '\x1b[31mcannot reach "db" <main>\x1b[0m after 31ms'),
      'level == "error" && message contains "cannot reach \\"db\\" <main> after"',
    ],
    [
      "a structured line, by its message field",
      new ComplexLogEntry({ msg: "refused: &#34;db&#34;:5432", n: 7 }, "c", 1, at, "fatal", "stdout", "{}"),
      'level == "fatal" && message.msg contains "refused: \\"db"',
    ],
    [
      "a field name that is not an identifier",
      new ComplexLogEntry({ "@message": "queue full" }, "c", 1, at, "error", "stdout", "{}"),
      'level == "error" && message["@message"] contains "queue full"',
    ],
    [
      "a stack trace, by its first line",
      new GroupedLogEntry(["Error: a &lt; b", "  at x.js:3"], "c", 1, at, "error", "stdout"),
      'level == "error" && message contains "Error: a < b"',
    ],
    [
      "a structured line with a literal tag in it",
      new ComplexLogEntry({ msg: "unexpected &lt;EOF&gt; near token" }, "c", 1, at, "error", "stdout", "{}"),
      'level == "error" && message.msg contains "unexpected <EOF> near token"',
    ],
    [
      "a stack trace with a literal tag in it",
      new GroupedLogEntry(["TypeError: bad List&lt;String&gt; given", "  at x.js:3"], "c", 1, at, "error", "stdout"),
      'level == "error" && message contains "TypeError: bad List<String> given"',
    ],
    [
      "nothing worded to match, so its level",
      new ComplexLogEntry({ code: 7 }, "c", 1, at, "error", "stdout", "{}"),
      'level == "error"',
    ],
  ])("matches %s", (_, entry, expression) => {
    const alert = alertForError(container, entry as never);
    expect(alert.logExpression).toBe(expression);
    expect(alert.containerExpression).toBe('name contains "api"');
  });
});

describe("useAlertForm", () => {
  test("previews a large integer as logged and leaves container numbers as numbers", async () => {
    const body =
      '{"matchedContainers":[{"id":"a","name":"web","labels":{},"stats":[],"memoryLimit":9223372036854771712}],' +
      '"matchedLogs":[{"ts":1,"m":{"order_id":1872934567890123457}}]}';
    vi.stubGlobal("fetch", async () => new Response(body));
    vi.stubGlobal(
      "EventSource",
      class {
        addEventListener() {}
      },
    );
    setActivePinia(createPinia());
    vi.spyOn(Container, "fromJSON").mockImplementation((c) => c as unknown as Container);
    const form = useAlertForm({ close: () => {} } as Parameters<typeof useAlertForm>[0]);
    form.containerExpression.value = "true";

    const { data } = await form.validatePreview();
    expect(form.containerResult.value?.error).toBeUndefined();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();

    expect(JSON.stringify(data?.matchedLogs?.[0].m)).toBe('{"order_id":1872934567890123457}');
    expect(data?.matchedContainers?.[0]).toHaveProperty("memoryLimit", 9223372036854771712);
  });
});
