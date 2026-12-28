import type { ViewLogLine } from "@/composable/logs/viewContext";

// Someone who isn't linked yet asked about a crash or an error line. The question is
// kept here through the link round trip, so they come back to its answer and not to a
// generic welcome. sessionStorage survives leaving for Cloud and coming back in the
// same tab, and nothing else.
const KEY = "DOZZLE_CLOUD_ASK";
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
  try {
    sessionStorage.setItem(KEY, JSON.stringify({ container: { id, name, host }, question, line, at: Date.now() }));
  } catch {
    // Blocked storage: linking still works, it just ends on the usual welcome.
  }
  try {
    await startCloudLink(from);
  } catch (e) {
    takeLinkQuestion();
    throw e;
  }
}

/** The question that started this link, once. */
export function takeLinkQuestion(): LinkQuestion | undefined {
  try {
    const raw = sessionStorage.getItem(KEY);
    sessionStorage.removeItem(KEY);
    if (!raw) return undefined;
    const { at, ...asked } = JSON.parse(raw) as LinkQuestion & { at: number };
    return Date.now() - at < MAX_AGE ? asked : undefined;
  } catch {
    return undefined;
  }
}
