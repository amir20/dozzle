declare global {
  interface JSON {
    rawJSON(text: string): unknown;
  }
}

/**
 * A logged number that JavaScript would print differently, as 1872934567890123457,
 * 10.50 or 1e3. It prints, and goes back to JSON, as it was logged. Number(n) is its value.
 */
export class LoggedNumber extends Number {
  readonly #text: string;
  constructor(text: string) {
    super(text);
    this.#text = text;
  }
  override toString() {
    return this.#text;
  }
  toJSON() {
    return JSON.rawJSON(this.#text);
  }
}

type Reviver = (key: string, value: unknown, context?: { source?: string }) => unknown;

const reviveNumber: Reviver = (_, value, context) =>
  typeof value === "number" && context?.source !== undefined && String(value) !== context.source
    ? new LoggedNumber(context.source)
    : value;

/**
 * JSON.parse for log lines, where a number has to read as it was logged: see
 * LoggedNumber. A browser that does not pass the source text to a reviver gets plain numbers.
 */
export function parseLogJson(text: string): any {
  return JSON.parse(text, reviveNumber as Parameters<JSON["parse"]>[1]);
}
