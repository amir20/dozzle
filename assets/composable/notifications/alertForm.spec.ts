/** @vitest-environment jsdom */
import { createPinia, setActivePinia } from "pinia";
import { describe, expect, test, vi } from "vitest";

import { Container } from "@/models/Container";
import { alertTargetFor, useAlertForm } from "./alertForm";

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
