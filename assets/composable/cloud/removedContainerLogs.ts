import type { CloudLogHit } from "./cloudLogSearch";
import { readCloud } from "./readCloud";
import { asLogEntry, type Level, type LogEntry, type LogEvent, type LogMessage } from "@/models/LogEntry";

interface BrowseResponse {
  hits?: CloudLogHit[];
  hasMore?: boolean;
  // Nanoseconds as a string: a JS number would round it.
  nextBefore?: string;
  nextAfter?: string;
  windowStart?: number;
}

// Cloud stores lines as logged, but the entry components render with v-html and
// expect what the live stream sends: every string value HTML-escaped by the server.
function escapeValues(value: unknown): unknown {
  if (typeof value === "string") return escapeHtml(value);
  if (Array.isArray(value)) return value.map(escapeValues);
  if (isObject(value)) {
    return Object.fromEntries(Object.entries(value).map(([k, v]) => [k, escapeValues(v)]));
  }
  return value;
}

// The furthest a deep link pages back looking for its line, at 200 lines a page.
const MAX_SEEK_PAGES = 10;
// shortcut: copy and download stop at 100 pages (20,000 lines); stream it from the server if people need more.
const MAX_EXPORT_PAGES = 100;

/**
 * A Cloud hit in the shape the live stream sends, so the same entry components
 * render it: same level colours, same JSON formatting, same multi-line groups.
 */
export function hitToLogEvent(hit: CloudLogHit, id: number): LogEvent {
  const stream: LogEvent["s"] = hit.stream === "stdout" || hit.stream === "stderr" ? hit.stream : "unknown";
  const base = {
    // Rounded: nanoseconds are past what a number holds, and a hair under is another millisecond.
    ts: Math.round(hit.ts / 1e6),
    id,
    l: (hit.level || "unknown").toLowerCase() as Level,
    s: stream,
    c: hit.containerId,
    rm: hit.message,
  };
  const trimmed = hit.message.trim();
  if (trimmed.startsWith("{")) {
    try {
      const parsed = parseLogJson(trimmed);
      if (parsed && typeof parsed === "object" && !Array.isArray(parsed))
        return { ...base, t: "complex", m: escapeValues(parsed) as LogEvent["m"] };
    } catch {
      // not JSON after all; a plain line
    }
  }
  if (trimmed.includes("\n")) return { ...base, t: "group", m: trimmed.split("\n").map((m) => ({ m: escapeHtml(m) })) };
  return { ...base, t: "single", m: escapeHtml(hit.message) };
}

/** A moment as the cursor Cloud pages by: nanoseconds, past what a number holds. */
export const cursorAt = (ms: number) => `${ms}000000`;

/**
 * One page of the lines Cloud stored for a container, or for several as one log: newest
 * first, back from `before`, or with `after` oldest first from there on.
 */
export async function fetchStoredLines(
  containers: string | string[],
  { before, after }: { before?: string; after?: string } = {},
  signal?: AbortSignal,
): Promise<BrowseResponse> {
  const query = new URLSearchParams(
    typeof containers === "string" ? { containerId: containers } : { containerIds: containers.join() },
  );
  query.set("limit", "200");
  if (before) query.set("before", before);
  if (after) query.set("after", after);
  const res = await readCloud(`/api/cloud/search/logs?${query}`, signal);
  if (res.status === 204) return {};
  if (!res.ok) throw new Error(`cloud browse failed: ${res.status}`);
  return (await res.json()) as BrowseResponse;
}

/** A stored line as an entry of a live view. Cloud's id for it is the one the stream gave it. */
export function storedLine(hit: CloudLogHit) {
  // A line without an id gets its time in microseconds, negated: real ids are never negative.
  const entry = asLogEntry(hitToLogEvent(hit, hit.logId || -Math.floor(hit.ts / 1000)));
  entry.fromCloud = true;
  return entry;
}

/**
 * The lines Dozzle Cloud stored for one removed container, read back through the
 * search route's browse mode: newest first from Cloud, kept oldest first here so
 * the view reads like a log. An older Cloud answers with nothing, never an error.
 */
export function useRemovedContainerLogs(containerId: Ref<string>) {
  const hits = shallowRef<CloudLogHit[]>([]);
  const loading = ref(false);
  const loadingMore = ref(false);
  const loaded = ref(false);
  const error = ref(false);
  const hasMore = ref(false);
  // An older page failed: there is more, it just could not be read this time.
  const olderFailed = ref(false);
  const windowStart = ref(0);
  let nextBefore = "";
  let aborter: AbortController | null = null;

  const fetchPage = (before: string, signal: AbortSignal) => fetchStoredLines(containerId.value, { before }, signal);

  function apply(body: BrowseResponse, older: boolean) {
    const page = [...(body.hits ?? [])].reverse();
    hits.value = older ? [...page, ...hits.value] : page;
    hasMore.value = !!body.hasMore && !!body.nextBefore;
    nextBefore = body.nextBefore ?? "";
    if (body.windowStart) windowStart.value = body.windowStart;
  }

  async function loadOlder() {
    if (loadingMore.value || !hasMore.value) return;
    loadingMore.value = true;
    olderFailed.value = false;
    const signal = aborter?.signal;
    try {
      apply(await fetchPage(nextBefore, signal!), true);
    } catch (e) {
      if ((e as DOMException)?.name !== "AbortError") olderFailed.value = true;
    } finally {
      loadingMore.value = false;
    }
  }

  /** The newest page, then older ones until `until` (ms) is covered, for a deep link. */
  async function load(until?: number) {
    aborter?.abort();
    aborter = new AbortController();
    hits.value = [];
    hasMore.value = false;
    olderFailed.value = false;
    windowStart.value = 0;
    error.value = false;
    loaded.value = false;
    loading.value = true;
    try {
      apply(await fetchPage("", aborter.signal), false);
      for (let page = 1; until !== undefined && page < MAX_SEEK_PAGES && hasMore.value; page++) {
        if ((hits.value[0]?.ts ?? 0) / 1e6 <= until) break;
        apply(await fetchPage(nextBefore, aborter.signal), true);
      }
      loaded.value = true;
    } catch (e) {
      if ((e as DOMException)?.name !== "AbortError") error.value = true;
    } finally {
      loading.value = false;
    }
  }

  /** Every stored line, oldest first, one per row as "time message", for copy and download. */
  async function exportText(): Promise<string> {
    const pages: CloudLogHit[][] = [];
    let before = "";
    for (let page = 0; page < MAX_EXPORT_PAGES; page++) {
      const body = await fetchPage(before, new AbortController().signal);
      pages.push(body.hits ?? []);
      if (!body.hasMore || !body.nextBefore) break;
      before = body.nextBefore;
    }
    return pages
      .flat()
      .reverse()
      .map((hit) => `${new Date(hit.ts / 1e6).toISOString()} ${hit.message}`)
      .join("\n");
  }

  onScopeDispose(() => aborter?.abort());

  // Entry ids key the rows and match ?logId=, so Cloud's line id is kept; a line
  // without one, or a repeat of one already used, gets a number of its own.
  const messages = computed<LogEntry<LogMessage>[]>(() => {
    const used = new Set<number>();
    let fallback = 0;
    return hits.value.map((hit) => {
      let id = hit.logId ?? 0;
      if (!id || used.has(id)) id = -++fallback;
      used.add(id);
      return asLogEntry(hitToLogEvent(hit, id));
    });
  });

  /** Cloud reaches back further than the oldest line it holds for this container. */
  const startReached = computed(() => loaded.value && !hasMore.value && (hits.value[0]?.ts ?? 0) > windowStart.value);

  return {
    hits,
    messages,
    loading,
    loadingMore,
    loaded,
    error,
    hasMore,
    olderFailed,
    windowStart,
    startReached,
    load,
    loadOlder,
    exportText,
  };
}
