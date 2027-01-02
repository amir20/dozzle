import { beforeEach, describe, expect, test, vi } from "vitest";
import { useBulkUpdate } from "./bulkUpdate";

vi.mock("@/stores/container", () => ({ useContainerStore: () => ({ containers: [] }) }));
vi.mock("@/stores/config", () => ({
  default: { base: "", enableActions: true },
  withBase: (path: string) => path,
}));
const { showToast } = vi.hoisted(() => ({ showToast: vi.fn() }));
vi.mock("@/composable/app/toast", () => ({ useToast: () => ({ showToast }) }));
vi.mock("vue-i18n", () => ({ useI18n: () => ({ t: (key: string) => key }) }));

let stream: (data: unknown) => void;

class FakeEventSource {
  addEventListener(_: string, listener: (e: MessageEvent) => void) {
    stream = (data) => listener({ data: JSON.stringify(data) } as MessageEvent);
  }
  close() {}
}

const job = (extra: object) => ({
  trigger: "manual",
  startedAt: "now",
  running: true,
  items: [{ host: "a", id: "1", name: "web", image: "web", status: "pulling" }],
  ...extra,
});

describe("useBulkUpdate", () => {
  let body: ReadableStreamDefaultController<Uint8Array>;
  const send = (data: object) =>
    body.enqueue(new TextEncoder().encode(`event: bulk-update\ndata: ${JSON.stringify(data)}\n\n`));

  beforeEach(() => {
    showToast.mockClear();
    vi.stubGlobal("EventSource", FakeEventSource);
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => new Response(new ReadableStream({ start: (controller) => void (body = controller) }))),
    );
  });

  const done = { running: false, finishedAt: "later", items: [{ ...job({}).items[0], status: "done" }] };

  test("follows its own job while the stream is from another swarm node", async () => {
    const { start, job: current } = useBulkUpdate();
    const finished = start([]);
    await vi.waitFor(() => expect(body).toBeDefined());
    send(job({}));
    await vi.waitFor(() => expect(current.value?.running).toBe(true));
    stream({ items: [], running: false });
    expect(current.value?.running).toBe(true);
    send(job(done));
    body.close();
    await finished;
    expect(showToast).toHaveBeenCalledWith(expect.objectContaining({ message: "updates.summary" }), expect.anything());
  });

  test("goes on with the stream when its request is cut", async () => {
    const { start, job: current } = useBulkUpdate();
    const finished = start([]);
    await vi.waitFor(() => expect(fetch).toHaveBeenCalled());
    await Promise.resolve();
    send(job({ startedAt: "again" }));
    await vi.waitFor(() => expect(current.value?.startedAt).toBe("again"));
    // The stream says it is over before the request is known to be cut.
    stream(job({ ...done, startedAt: "again" }));
    body.error(new Error("cut"));
    await finished;
    expect(showToast).toHaveBeenCalledOnce();
  });
});
