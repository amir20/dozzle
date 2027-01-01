import type { RouteLocationRaw } from "vue-router";
import { momentRoute } from "@/composable/containers/appForwarding";

/**
 * A moment in a container's log stream. `logId` pinpoints an exact line when
 * the caller knows it (Dozzle stamps the same FNV-32a hash Cloud returns);
 * `query` pre-fills the search box so the reader lands with the term already
 * highlighted.
 */
export type LogMoment = {
  containerId: string;
  date: Date;
  logId?: string | number;
  query?: string;
};

/**
 * Build the route for "show me the lines": the moment
 * something happened in a container, on its app's page, or by the container's id when it is gone.
 *
 * This is the one move Dozzle can make that Cloud cannot, so alerts, findings
 * and assistant answers all end here rather than linking back out. Everything
 * that wants it builds the destination the same way, through this.
 */
export function logMomentRoute({ containerId, date, logId, query }: LogMoment): RouteLocationRaw {
  const params: Record<string, string> = {};
  // A logId of 0 means "not log-anchored" — metric and event alerts carry no
  // line — so it is dropped rather than sent as a target that matches nothing.
  if (logId !== undefined && logId !== 0 && logId !== "0") {
    params.logId = String(logId);
  }
  if (query) {
    params.q = query;
  }

  const datetime = date.toISOString();
  return (
    momentRoute(containerId, datetime, params) ?? {
      name: "/container/[id].time.[datetime]",
      params: { id: containerId, datetime },
      query: params,
    }
  );
}

/**
 * Navigate to a moment, and return the resolved absolute URL so callers that
 * want to copy or share it don't rebuild the route themselves.
 */
export function useLogJump() {
  const router = useRouter();

  return {
    jumpTo(moment: LogMoment) {
      return router.push(logMomentRoute(moment));
    },
    hrefFor(moment: LogMoment) {
      const { href } = router.resolve(logMomentRoute(moment));
      return new URL(href, window.location.origin).href;
    },
  };
}

/** Counts jumps to the time a page is already opened on, whose address stays the same. It is part of the page's key. */
export const repeatedJumps = ref(0);

/**
 * Opens the app's page being read on a moment, or live without one. Back returns to the
 * lines that were on screen, not to the end of the log.
 */
export function useGoToMoment() {
  const route = useRoute();
  const router = useRouter();
  const { paused, visible } = useScrollContext();

  return (at?: Date) => {
    const { at: _, logId: __, since: ___, ...query } = route.query;
    const place = (moment?: Date) => ({
      path: route.path,
      query: moment ? { ...query, at: moment.toISOString() } : query,
    });
    const to = place(at);
    if (router.resolve(to).fullPath === route.fullPath) return void repeatedJumps.value++;
    // Not through the router: that would load those lines again on the way out. `current` is
    // what it writes back over the address as it leaves.
    if (paused.value && visible.value) {
      const { href, fullPath } = router.resolve(place(visible.value.from));
      window.history.replaceState({ ...window.history.state, current: fullPath }, "", href);
    }
    return router.push(to);
  };
}
