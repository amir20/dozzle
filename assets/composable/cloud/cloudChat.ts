import type { ViewContext, ViewLogLine } from "@/composable/logs/viewContext";
import type { ChatVisual } from "@/composable/cloud/chatVisuals";
import { i18n } from "@/modules/i18n";

const { t } = i18n.global;

/** A failure the reader sees, so it is phrased in their language. Cloud codes
 *  we do not know about fall back to whatever prose came with them. */
function errorText(code?: string, text?: string) {
  if (code === "not_configured") return t("cloud-chat.error-not-configured");
  if (code === "unavailable" || !text) return t("cloud-chat.error-unavailable");
  return text;
}

/** One entry in a turn's progress trail, as cloud sent it. See cloud.proto. */
export type ChatStep = {
  id: number;
  /** Cloud's tool name; empty for a model round. */
  tool?: string;
  /** What a model round is doing: reading | reviewing | writing | retrying. */
  phase?: string;
  /** Cloud's English, for a tool or phase this build has no words for. */
  label: string;
  detail?: string;
  state: "running" | "done" | "failed";
  /** Results the call returned; 0 is nothing found, -1 not a count. */
  count: number;
  summary?: string;
  durationMs: number;
};

export type ChatMessage = {
  role: "user" | "assistant";
  text: string;
  /** What the assistant did on the way to this answer, in the order it began. */
  steps?: ChatStep[];
  /** When the turn started, and how long it took once it is over. */
  startedAt?: number;
  ms?: number;
  /** The context the turn was asked with, shown above a user message so the
   *  thread records what the assistant was looking at when it answered. */
  view?: ViewContext;
  error?: boolean;
  /** Pictures cloud drew under the answer, measured server-side. */
  visuals?: ChatVisual[];
};

/**
 * One assistant thread, shared across the app.
 *
 * The panel is persistent, so "initiating" only happens once: after that the
 * user changes what they are asking about by navigating. That is why the thread
 * lives here rather than inside the panel component, and why closing the panel
 * does not end the conversation. Which panel is open is the rail's business.
 */
const messages = ref<ChatMessage[]>([]);
const status = ref("");
// What Dozzle is doing, as a token it sends instead of a sentence: the server
// has no locale, so the phrase is picked in the browser. Cloud's own status
// lines arrive as prose and land in `status` instead.
const activity = ref("");
const streaming = ref(false);
// The line the user pointed at, held until it is sent. Asking "why?" from a log
// row means that row, and nothing about the composer says so on its own.
const focused = ref<ViewLogLine>();
// Cloud keeps the thread too, so after Clear the next turn tells it to forget.
// Counted, not a flag: a Clear while an answer streams must outlive that turn.
let clears = 0;
let clearsSent = 0;

export function useCloudChat() {
  const { openRail, closeRail } = useCloudRail();

  function openPane() {
    openRail("chat");
  }

  /** Opens the assistant with one line attached, from a log row's menu. */
  function askAboutLine(line: ViewLogLine) {
    focused.value = line;
    openRail("chat");
  }

  function clearFocus() {
    focused.value = undefined;
  }

  /** Start over. The thread is the only thing the assistant remembers, so this
   *  is also how you tell it to stop carrying an answer that went nowhere. */
  function reset() {
    clears++;
    messages.value = [];
    focused.value = undefined;
    status.value = "";
    activity.value = "";
  }

  function closePane() {
    // The thread survives. Reopening into a blank box loses whatever you were
    // half way through.
    closeRail();
  }

  async function ask(message: string, context: ViewContext) {
    if (!message.trim() || streaming.value) return;
    const asOf = clears;

    // The focus belongs to the turn that was composed with it on screen, not to
    // the thread: the next question is about whatever the user is looking at
    // then.
    const view: ViewContext = focused.value ? { ...context, focused: focused.value } : context;
    focused.value = undefined;

    messages.value.push({ role: "user", text: message, view });
    const reply = reactive<ChatMessage>({ role: "assistant", text: "", steps: [], startedAt: Date.now() });
    messages.value.push(reply);
    streaming.value = true;
    status.value = "";
    activity.value = "";

    try {
      const res = await fetch(withBase("/api/cloud/chat"), {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ message, view, newThread: asOf !== clearsSent }),
      });

      if (!res.ok || !res.body) {
        reply.text = errorText();
        reply.error = true;
        return;
      }

      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      let buffer = "";

      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });

        // SSE frames are separated by a blank line; each carries one JSON event.
        const frames = buffer.split("\n\n");
        buffer = frames.pop() ?? "";
        for (const frame of frames) {
          const line = frame.split("\n").find((l) => l.startsWith("data: "));
          if (!line) continue;
          const event = JSON.parse(line.slice(6));
          if (event.kind === "delta") {
            reply.text += event.text;
            status.value = "";
            activity.value = "";
          } else if (event.kind === "reset") {
            // The model fell back, or a round turned into a tool call. What has
            // been shown is no longer part of the answer.
            reply.text = "";
          } else if (event.kind === "step" && event.step) {
            // Sent on start and again on finish under the same id.
            const step = event.step as ChatStep;
            const steps = reply.steps!;
            const i = steps.findIndex((s) => s.id === step.id);
            if (i === -1) steps.push(step);
            else steps[i] = step;
          } else if (event.kind === "status") {
            // One or the other, never both stacked: whichever arrived last is
            // what is happening now.
            status.value = event.text ?? "";
            activity.value = event.activity ?? "";
          } else if (event.kind === "done") {
            reply.visuals = event.visuals ?? [];
            // Kept until a turn lands, so one that failed asks to forget again.
            clearsSent = asOf;
          } else if (event.kind === "error") {
            reply.text = errorText(event.code, event.text);
            reply.error = true;
          }
        }
      }
    } catch {
      reply.text = errorText();
      reply.error = true;
    } finally {
      reply.ms = Date.now() - reply.startedAt!;
      streaming.value = false;
      status.value = "";
      activity.value = "";
    }
  }

  return { messages, status, activity, streaming, focused, ask, askAboutLine, clearFocus, reset, openPane, closePane };
}
