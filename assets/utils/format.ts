import { stripImageDigest } from "./image";

export function formatBytes(
  bytes: number,
  { decimals = 2, short = false }: { decimals?: number; short?: boolean } = { decimals: 2, short: false },
) {
  if (!Number.isFinite(bytes) || bytes === 0) return short ? "0B" : "0 Bytes";
  const k = 1024;
  const dm = decimals < 0 ? 0 : decimals;
  const sizes = ["Bytes", "KB", "MB", "GB", "TB", "PB", "EB", "ZB", "YB"];
  const sign = bytes < 0 ? "-" : "";
  const abs = Math.abs(bytes);
  // Clamp the index: an average under one byte, or a size past YB, would
  // otherwise index outside the unit table and throw.
  let i = Math.min(Math.max(Math.floor(Math.log(abs) / Math.log(k)), 0), sizes.length - 1);
  let value = parseFloat((abs / Math.pow(k, i)).toFixed(dm));
  // Rounding can push the value up to the next unit: 1048575 bytes is "1 MB",
  // not "1024 KB". formatRate's fixed-width column relies on this too.
  if (value >= k && i < sizes.length - 1) {
    i++;
    value = parseFloat((abs / Math.pow(k, i)).toFixed(dm));
  }
  if (short) {
    return sign + value + sizes[i].charAt(0);
  } else {
    return sign + value + " " + sizes[i];
  }
}

// Bytes per second, at three significant figures at most so a fixed-width column
// can reserve the worst case ("1023K/s" is 7 characters).
export function formatRate(bytes: number) {
  // A cloud bucket's rate is an average, so it can sit below one byte. That
  // reads as no traffic in a rate column, whatever formatBytes would say.
  if (bytes < 1) return "0B/s";
  // Drop the decimal once the scaled value reaches three digits: "105K/s" reads
  // the same as "105.3K/s" at this size and costs two fewer characters.
  const scaled = bytes / 1024 ** Math.floor(Math.log(bytes) / Math.log(1024));
  return formatBytes(bytes, { short: true, decimals: scaled >= 100 ? 0 : 1 }) + "/s";
}

/**
 * How far back a moment is, short enough for a chart corner: "-45s", "-4m", "-12m 30s".
 * Unit letters only, so it reads the same in every locale.
 */
export function formatAgo(ms: number) {
  const seconds = Math.max(0, Math.round(ms / 1000));
  if (seconds < 60) return `-${seconds}s`;
  const rest = seconds % 60;
  return `-${Math.floor(seconds / 60)}m${rest ? ` ${rest}s` : ""}`;
}

/**
 * An image reference without its tag or digest, so a key built from it survives
 * an upgrade. Only a colon in the last path segment starts a tag: one earlier
 * is a registry port, and splitting there made every image on
 * `localhost:5000/...` share the key `localhost`, so their saved field
 * visibility leaked into each other.
 */
export function stripVersion(label: string) {
  const ref = stripImageDigest(label);
  const tag = ref.indexOf(":", ref.lastIndexOf("/") + 1);
  return tag === -1 ? ref : ref.slice(0, tag);
}

export function hashCode(str: string) {
  let hash = 0;
  for (let i = 0; i < str.length; i++) {
    hash = (hash << 5) - hash + str.charCodeAt(i);
    hash |= 0;
  }
  return hash;
}

/**
 * Escapes a string for safe inclusion in HTML. Needed wherever untrusted text
 * ends up inside a `v-html` binding, such as toast messages, since vue-i18n
 * does not escape interpolated values.
 */
export function escapeHtml(value: string) {
  return value
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

/**
 * Decodes server-rendered log HTML (escaped entities, URL anchors, `<mark>` search hits)
 * back to plain text. Starts in body mode so leading whitespace is not dropped into `<head>`,
 * preserving indented tracebacks and padded field values.
 */
export function htmlToText(html: string): string {
  if (!html.includes("<") && !html.includes("&")) return html;
  return new DOMParser().parseFromString("<body>" + html, "text/html").body.textContent ?? "";
}

/**
 * Wraps a value spliced into a translated sentence (a container name, an image, a path)
 * in Unicode isolates, the text form of `<bdi>`. Without them, in a right-to-left
 * sentence a name like `api-v2` or a trailing `/` reorders with the words around it.
 * Unlike `<bdi>` it also works inside a `title` or `placeholder`.
 */
export function isolate(value: string | number | undefined | null): string {
  return value === undefined || value === null ? "" : `⁨${value}⁩`;
}
