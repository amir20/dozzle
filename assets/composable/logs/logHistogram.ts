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

type Response = {
  start: string;
  width: number;
  total: number[];
  errors: number[];
  scannedFrom?: string;
  before?: string;
  after?: string;
};

const optionalDate = (value?: string) => (value ? new Date(value) : undefined);

const toHistogram = (body: Response): LogHistogram => ({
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
      const responses = await Promise.all(
        list.map(({ host, id }) =>
          fetch(withBase(`/api/hosts/${host}/containers/${id}/logs/histogram?${params}`), { signal: limited }),
        ),
      );
      if (responses.some((r) => r.status === 501)) {
        unsupported.value = true;
        data.value = undefined;
        return;
      }
      // One of several can be removed between the list and this; the others still count.
      const found = list.length > 1 ? responses.filter((r) => r.status !== 404) : responses;
      const bad = found.find((r) => !r.ok);
      if (bad) throw new Error(await bad.text());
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
