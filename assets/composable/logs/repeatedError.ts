import { ComplexLogEntry, GroupedLogEntry, SimpleLogEntry, type LogEntry, type LogMessage } from "@/models/LogEntry";
import { repeatKey } from "@/utils/readable";

/** How many times an error has to come up in the loaded lines before it is worth a question. */
export const REPEATED_ERROR_MIN = 10;

// Ids, addresses, counts and times change on every occurrence of the same error.
const mask = (text: string) =>
  text
    .replace(/\x1b\[[0-9;]*m/g, "")
    .replace(/\b[0-9a-f]{8}-[0-9a-f-]{27}\b/gi, "#")
    .replace(/\b(?=[0-9a-f]*\d)[0-9a-f]{7,}\b/gi, "#")
    .replace(/\d+/g, "#")
    .trim();

/** What an error line says with its changing parts masked, or undefined for any other line. */
export function errorKey(entry: LogEntry<LogMessage>): string | undefined {
  if (!keys.has(entry)) keys.set(entry, readKey(entry));
  return keys.get(entry);
}

// Every flush counts the whole window again, and a line never changes what it says.
const keys = new WeakMap<LogEntry<LogMessage>, string | undefined>();

function readKey(entry: LogEntry<LogMessage>): string | undefined {
  if (entry.level !== "error" && entry.level !== "fatal") return undefined;
  let says: string | undefined;
  if (entry instanceof SimpleLogEntry) says = entry.message.slice(entry.timestampPrefix);
  else if (entry instanceof GroupedLogEntry) says = entry.message[0]?.slice(entry.timestampPrefixes[0] ?? 0);
  else if (entry instanceof ComplexLogEntry) says = repeatKey(entry.message);
  const text = says && mask(says);
  return text ? `${entry.containerID}\u0000${text}` : undefined;
}

/** `line` is the occurrence the offer sits under. */
export type RepeatedError = { key: string; count: number; line: LogEntry<LogMessage> };

/** The error that comes up most in these lines, if any comes up often enough. */
export function findRepeatedError(messages: LogEntry<LogMessage>[]): RepeatedError | undefined {
  const seen = new Map<string, RepeatedError>();
  for (const line of messages) {
    const key = errorKey(line);
    if (key !== undefined) seen.set(key, { key, count: (seen.get(key)?.count ?? 0) + 1, line });
  }
  let top: RepeatedError | undefined;
  for (const error of seen.values()) {
    if (error.count >= REPEATED_ERROR_MIN && error.count > (top?.count ?? 0)) top = error;
  }
  return top;
}

/**
 * What to offer now, given what was offered before. An offer stays under its line, and on
 * its error, until that line leaves the window: following every new occurrence, or
 * coming and going as the count hovers around the minimum, would move the logs under
 * someone reading them.
 */
export function nextRepeatedError(messages: LogEntry<LogMessage>[], held?: RepeatedError): RepeatedError | undefined {
  // By id: the viewer builds structured entries anew on every render.
  const line = held && messages.find((m) => m.id === held.line.id && m.containerID === held.line.containerID);
  if (!held || !line) return findRepeatedError(messages);
  const count = messages.reduce((n, line) => (errorKey(line) === held.key ? n + 1 : n), 0);
  return count === held.count && line === held.line ? held : { ...held, count, line };
}
