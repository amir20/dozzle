export const quote = (name: string) => `"${name.replaceAll('"', '""')}"`;

/**
 * The query SQL Analytics opens with when a numeric field is charted from LogDetails.
 * `logs` is built by unnesting each line's JSON, so a top-level key is a column and a
 * nested one is a struct field reached through it. TRY_CAST keeps the rows where the
 * same key held text from failing the whole query.
 * The cast rounds past 2^53, so a field whose `value` is that large is queried without it.
 * If the key also held text, that lists the values with no chart: a cast to an integer
 * type would drop ids past int64 and round decimals.
 */
export function numericFieldQuery(key: string[], value: number): string {
  const path = key.length > 1 ? ["logs", ...key].map(quote).join(".") : quote(key[0]);
  const cast = `TRY_CAST(${path} AS DOUBLE)`;
  const column = Math.abs(value) > Number.MAX_SAFE_INTEGER ? path : cast;
  return `SELECT ${column} AS ${quote(key.join("."))}\nFROM logs\nWHERE ${cast} IS NOT NULL`;
}
