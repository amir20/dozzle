/** Drops a trailing `@sha256:...` digest, leaving `registry/name:tag`. */
export function stripImageDigest(image: string): string {
  return image.replace(/@sha.*/, "");
}

/** Splits a reference into its name and tag, `latest` when it names none. The digest is dropped. */
export function splitImageTag(image: string): { name: string; tag: string } {
  const ref = stripImageDigest(image);
  const colon = ref.lastIndexOf(":");
  // The colon of a registry port comes before a slash.
  if (colon <= ref.lastIndexOf("/")) return { name: ref, tag: "latest" };
  return { name: ref.slice(0, colon), tag: ref.slice(colon + 1) };
}

const byVersion = new Intl.Collator("en", { numeric: true });
// "1.28-alpine" and "1.31.2-alpine" have one shape, "1.31" another.
const tagShape = (tag: string) => tag.replace(/\d+(\.\d+)*/g, "0");

/**
 * Tags to offer someone on `current`, newest version first. The ones written like
 * it lead, so 1.28-alpine is offered 1.31-alpine before the rest; from a tag with
 * no version, such as latest, plain versions lead.
 */
export function rankTags(tags: string[], current: string): string[] {
  const shape = tagShape(current);
  const leads = (tag: string) => (/\d/.test(current) ? tagShape(tag) === shape : /^v?\d+(\.\d+)*$/.test(tag));
  const sorted = tags.toSorted((a, b) => byVersion.compare(b, a));
  return [...sorted.filter(leads), ...sorted.filter((tag) => !leads(tag))];
}

/** The tags containing what was typed, those starting with it first. */
export function searchTags(ranked: string[], query: string): string[] {
  const q = query.toLowerCase();
  const found = ranked.filter((tag) => tag.toLowerCase().includes(q));
  const starts = (tag: string) => tag.toLowerCase().startsWith(q);
  return [...found.filter(starts), ...found.filter((tag) => !starts(tag))];
}

/** Whether a reference is a bare image id, which has no tag to change. */
export const isImageId = (image: string) => /^(sha256:)?[0-9a-f]{12,64}$/.test(image);

/**
 * A Docker image reference short enough for a table cell: `name:tag`, with the
 * registry, org path and digest gone. The tag is what people scan for, and with the
 * org kept a long path like `victoriametrics/victoria-metrics` truncated the tag away.
 * Callers put the full reference in a tooltip.
 *
 * A bare image id (what Docker reports once the tag is gone) shortens to the 12
 * characters `docker ps` shows.
 */
export function shortImageRef(image: string | undefined): string {
  if (!image) return "";

  const id = image.match(/^(?:sha256:)?([0-9a-f]{64})$/);
  if (id) return id[1].slice(0, 12);

  // The last path segment is `name:tag`. A registry port ("registry:5000/app")
  // only ever sits in an earlier segment, so it never reaches this one.
  return stripImageDigest(image).split("/").filter(Boolean).pop() ?? "";
}
