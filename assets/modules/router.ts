import { type App } from "vue";
import { createRouter, createWebHistory, type Router } from "vue-router";
import { routes } from "vue-router/auto-routes";
import { setupLayouts } from "virtual:generated-layouts";
import config from "@/stores/config";
import { guardSettingsRoutes, isSettingsPageSwitch, settingsPages } from "@/composable/app/settingsPages";
import { isLogRoute } from "@/composable/app/mobileShell";
import { momentRoute } from "@/composable/containers/appForwarding";

export const router = createRouter({
  history: createWebHistory(withBase("/")),
  routes: setupLayouts([...routes]),
  // Only hashes that name something on the page are honoured. Everything else
  // keeps the browser's own behaviour, which is what the log views want: they
  // restore their own scroll position. `#cloudLinked` is a signal to the cloud
  // popover rather than an anchor, so it has to fall through rather than warn. Switching
  // settings pages starts the new page at its top, and so does leaving a log view for
  // any other page: the document was scrolled to the bottom of the stream, and the
  // dashboard opened at its own last row with its header out of sight. Back still
  // restores where the page was.
  scrollBehavior: (to, from, savedPosition) => {
    if (to.hash && document.querySelector(to.hash)) return { el: to.hash };
    if (isSettingsPageSwitch(to.path, from.path)) return { top: 0 };
    if (isLogRoute(from) && !isLogRoute(to)) return savedPosition ?? { top: 0 };
    return undefined;
  },
});

// After an upgrade the hashed chunks of the old build are gone, so a route this tab has not
// visited yet fails to import. Reloading swaps in the new build instead of showing a dead route.
const isStaleChunkError = (error: unknown) =>
  error instanceof Error && /dynamically imported module|Importing a module script failed/i.test(error.message);

// Every page chunk together is ~50 KB brotli, a quarter of the entry chunk, but importing one
// cold still blocks the navigation long enough to read as lag. Warming them once the app is idle
// makes every later navigation resolve straight from the module cache, on mobile too. One page at
// a time: over plain HTTP the browser has six connections, and the event and log streams need two.
export const prefetchRoutes = async (router: Router) => {
  const loaders = router
    .getRoutes()
    .map((route) => route.components?.default)
    .filter((component): component is () => Promise<unknown> => typeof component === "function");

  for (const load of loaders) await load().catch(() => {});
};

const whenIdle = (callback: () => void) =>
  "requestIdleCallback" in window ? requestIdleCallback(callback, { timeout: 2_000 }) : setTimeout(callback, 500);

export const install = (app: App) => {
  let prefetching = false;
  let navigating = false;

  router.beforeEach(() => {
    navigating = true;
  });
  // Every link by container id lands on its app, without the container page in between.
  router.beforeEach((to) => {
    if (to.name === "/container/[id].time.[datetime]") {
      return momentRoute(to.params.id, to.params.datetime, to.query);
    }
    if (to.name !== "/container/[id]") return;
    const path = useContainerStore().soleCopyRoute(to.params.id);
    if (path) return { path, query: to.query, hash: to.hash };
  });
  guardSettingsRoutes(router, settingsPages(config));
  router.afterEach(() => {
    navigating = false;
  });

  window.addEventListener("vite:preloadError", (event) => {
    // A background prefetch that fails offline must not yank the page out from under someone
    // reading logs. Cancelling swallows the error, which the prefetch ignores anyway; a real
    // navigation still reloads.
    if (prefetching && !navigating) {
      event.preventDefault();
      return;
    }
    window.location.reload();
  });

  router.onError((error, to) => {
    navigating = false;
    if (isStaleChunkError(error)) {
      window.location.href = router.resolve(to).href;
    }
  });

  app.use(router);

  // Save-Data means the browser is asking us not to spend bytes speculatively.
  if (!(navigator as Navigator & { connection?: { saveData?: boolean } }).connection?.saveData) {
    const prefetch = () => {
      prefetching = true;
      prefetchRoutes(router).finally(() => (prefetching = false));
    };
    // The page being opened goes first. One that fails to load is handled by onError above.
    router.isReady().then(
      () => whenIdle(prefetch),
      () => {},
    );
  }
};
