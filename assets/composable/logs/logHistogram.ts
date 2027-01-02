import type { Container } from "@/models/Container";

export type HistogramWindow = { from: Date; to: Date };

export type LogHistogram = {
  start: Date;
  /** Bucket width in milliseconds. */
  width: number;
  total: number[];
  errors: number[];
  /** Set when the count stopped short: buckets that end before it are unknown, not empty. */
  scannedFrom?: Date;
  /** Only for a window with no lines: the newest line before it and the oldest after. */
  before?: Date;
  after?: Date;
};

type HistogramBody = {
  start: string;
  width: number;
  total: number[];
  errors: number[];
  scannedFrom?: string;
  before?: string;
  after?: string;
};

const optionalDate = (value?: string) => (value ? new Date(value) : undefined);

const toHistogram = (body: HistogramBody): LogHistogram => ({
  start: new Date(body.start),
  width: body.width * 1000,
  total: body.total,
  errors: body.errors,
  scannedFrom: optionalDate(body.scannedFrom),
  before: optionalDate(body.before),
  after: optionalDate(body.after),
});

// A bucket is known only where every container was counted, so the latest start wins.
function addHistograms([first, ...rest]: LogHistogram[]): LogHistogram {
  const latest = (a?: Date, b?: Date) => (a && b ? (a > b ? a : b) : (a ?? b));
  const earliest = (a?: Date, b?: Date) => (a && b ? (a < b ? a : b) : (a ?? b));
  return rest.reduce(
    (sum, h) => ({
      ...sum,
      total: sum.total.map((n, i) => n + (h.total[i] ?? 0)),
      errors: sum.errors.map((n, i) => n + (h.errors[i] ?? 0)),
      scannedFrom: latest(sum.scannedFrom, h.scannedFrom),
      before: latest(sum.before, h.before),
      after: earliest(sum.after, h.after),
    }),
    first,
  );
}

export const isEmptyHistogram = (h: LogHistogram) => h.total.every((n) => n === 0);

// A browser keeps about six connections to a server on plain HTTP. The live streams hold some, and
// the lines the reader asks for need one while a big log is still being counted. A host counts two
// at a time itself, so more only helps where there are more hosts.
const atOnce = (hosts: number) => Math.min(4, 2 * hosts);

/** What each answer was, or why there is none, in the same order. */
async function askEach(urls: string[], limit: number, signal: AbortSignal) {
  const answers: (Response | Error)[] = [];
  let next = 0;
  const ask = async () => {
    while (next < urls.length) {
      const i = next++;
      answers[i] = await fetch(urls[i], { signal }).catch((e) => e as Error);
      // Counting on after the time is up would only keep the disks busy.
      signal.throwIfAborted();
    }
  };
  await Promise.all(Array.from({ length: limit }, ask));
  return answers;
}

/**
 * Lines per bucket across a window, counted next to the log by the server. Several
 * containers are added up: one window gives every one of them the same buckets.
 *
 * Asks again only when the window changes, a little after it settles, so a
 * drag on the chart does not send a request per pixel. A newer request aborts
 * the one in flight.
 */
export function useLogHistogram(
  containers: Ref<Container | Container[]>,
  window: Ref<HistogramWindow | undefined>,
  buckets: MaybeRefOrGetter<number> = 60,
  /** A count that takes longer has failed. */
  timeout?: number,
) {
  const data = shallowRef<LogHistogram>();
  const loading = ref(false);
  // An agent older than the server cannot count; the chart is then left out.
  const unsupported = ref(false);
  // The last count did not come back, as with a log driver that cannot be read.
  const failed = ref(false);
  let controller: AbortController | undefined;

  async function load() {
    controller?.abort();
    const w = window.value;
    if (!w || unsupported.value) return;
    controller = new AbortController();
    const { signal } = controller;
    const limited = timeout ? AbortSignal.any([signal, AbortSignal.timeout(timeout)]) : signal;
    const params = new URLSearchParams({
      from: w.from.toISOString(),
      to: w.to.toISOString(),
      buckets: String(toValue(buckets)),
    });
    const list = [containers.value].flat();
    loading.value = true;
    try {
      const answers = await askEach(
        list.map(({ host, id }) => withBase(`/api/hosts/${host}/containers/${id}/logs/histogram?${params}`)),
        atOnce(new Set(list.map((c) => c.host)).size),
        limited,
      );
      if (answers.some((r) => r instanceof Response && r.status === 501)) {
        unsupported.value = true;
        data.value = undefined;
        return;
      }
      // One of several can be gone by now, or have a log driver that cannot be read; the others still count.
      const found = answers.filter((r): r is Response => r instanceof Response && r.ok);
      if (found.length === 0) {
        const bad = answers.find((r) => list.length === 1 || !(r instanceof Response) || r.status !== 404);
        if (bad) throw bad instanceof Response ? new Error(await bad.text()) : bad;
      }
      const histograms = await Promise.all(found.map(async (r) => toHistogram(await r.json())));
      if (histograms.length) data.value = addHistograms(histograms);
      failed.value = false;
    } catch (e) {
      if (signal.aborted) return;
      failed.value = true;
      console.error(e);
    } finally {
      if (!signal.aborted) loading.value = false;
    }
  }

  // One string: the containers are live objects, and an array would read as new on every change to them.
  const ids = computed(() =>
    [containers.value]
      .flat()
      .map((c) => c.id)
      .join(),
  );
  // The one on the old agent may be gone from the new list, and its answer still on the way.
  watch(ids, () => {
    controller?.abort();
    unsupported.value = false;
  });

  const debounced = useDebounceFn(load, 150);
  watch(
    () => [window.value?.from.getTime(), window.value?.to.getTime(), toValue(buckets), ids.value].join(),
    () => debounced(),
    { immediate: true },
  );
  onScopeDispose(() => controller?.abort());

  return { data, loading, unsupported, failed };
}
