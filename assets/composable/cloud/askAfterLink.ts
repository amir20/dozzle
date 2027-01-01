import type { ViewLogLine } from "@/composable/logs/viewContext";
import type { AlertPrefill } from "@/composable/notifications/alertForm";

// Someone who isn't linked yet asked about a crash or an error line. The question is
// kept here through the link round trip, so they come back to its answer and not to a
// generic welcome. sessionStorage survives leaving for Cloud and coming back in the
// same tab, and nothing else.
const KEY = "DOZZLE_CLOUD_ASK";
const ALERT_KEY = "DOZZLE_CLOUD_ALERT";
// A link given up on must not answer an old question when the tab links later.
const MAX_AGE = 30 * 60 * 1000;

export type LinkQuestion = {
  container: { id: string; name: string; host: string };
  question: string;
  /** The error line asked about; a crash has none. */
  line?: ViewLogLine;
};

export async function linkToAsk(from: "crash" | "log", { container, question, line }: LinkQuestion) {
  const { id, name, host } = container;
  await linkKeeping(KEY, { container: { id, name, host }, question, line }, from);
}

/** Links to have somewhere to send an alert, keeping what the form already holds. */
export const linkToAlert = (draft: AlertPrefill) => linkKeeping(ALERT_KEY, draft, "notifications");

async function linkKeeping(key: string, value: object, from: "crash" | "log" | "notifications") {
  // Only one thing waits for a link at a time.
  dropLinkAsk();
  try {
    sessionStorage.setItem(key, JSON.stringify({ ...value, at: Date.now() }));
  } catch {
    // Blocked storage: linking still works, it just ends on the usual welcome.
  }
  try {
    await startCloudLink(from, true);
  } catch (e) {
    take(key);
    throw e;
  }
}

/** The question that started this link, once. */
export const takeLinkQuestion = () => take<LinkQuestion>(KEY);

/** The alert that was being written when this link started, once. */
export const takeLinkAlert = () => take<AlertPrefill>(ALERT_KEY);

export function dropLinkAsk() {
  take(KEY);
  take(ALERT_KEY);
}

/** Set by the welcome on the way back from linking, done or failed, with an alert half written; the notifications page opens it. */
export const alertToFinish = shallowRef<AlertPrefill>();

function take<T extends object>(key: string): T | undefined {
  try {
    const raw = sessionStorage.getItem(key);
    sessionStorage.removeItem(key);
    if (!raw) return undefined;
    const { at, ...value } = JSON.parse(raw) as T & { at: number };
    return Date.now() - at < MAX_AGE ? (value as unknown as T) : undefined;
  } catch {
    return undefined;
  }
}
