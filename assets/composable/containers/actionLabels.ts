/**
 * Whether labels pass the user's action_filters, read the way the server reads
 * them (container.MatchesLabelFilter): "key" asks for the label, "key=value" for
 * that value, several values of one key are alternatives, and different keys
 * must all match. Without action_filters everything passes.
 */
export function matchesActionLabels(labels: Record<string, string>) {
  const values = new Map<string, string[]>();
  for (const entry of config.actionLabels ?? []) {
    const at = entry.indexOf("=");
    const key = at === -1 ? entry : entry.slice(0, at);
    const allowed = values.get(key) ?? [];
    if (at !== -1) allowed.push(entry.slice(at + 1));
    values.set(key, allowed);
  }
  for (const [key, allowed] of values) {
    if (!Object.hasOwn(labels, key)) return false;
    if (allowed.length > 0 && !allowed.includes(labels[key])) return false;
  }
  return true;
}
