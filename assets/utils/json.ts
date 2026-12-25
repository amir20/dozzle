declare global {
  interface JSON {
    rawJSON(text: string): unknown;
  }
}

type Reviver = (key: string, value: unknown, context?: { source?: string }) => unknown;

const reviveLargeInteger: Reviver = (_, value, context) =>
  typeof value === "number" && !Number.isSafeInteger(value) && /^-?\d+$/.test(context?.source ?? "")
    ? BigInt(context!.source!)
    : value;

/**
 * JSON.parse for log lines. A number loses digits past 2^53, so a larger integer
 * comes back as a bigint, printed as it was logged. A browser that does not pass
 * the source text to a reviver still rounds it.
 */
export function parseLogJson(text: string): any {
  // Most lines have no number this long, and a reviver makes parsing slower.
  return /\d{16}/.test(text) ? JSON.parse(text, reviveLargeInteger as Parameters<JSON["parse"]>[1]) : JSON.parse(text);
}

/** JSON.stringify for what parseLogJson returns: on its own it throws on a bigint. */
export function stringifyLogJson(value: unknown, space?: number): string {
  return JSON.stringify(value, (_, v) => (typeof v === "bigint" ? JSON.rawJSON(String(v)) : v), space);
}
