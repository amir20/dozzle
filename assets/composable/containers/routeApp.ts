import type { App } from "@/models/appKey";

/**
 * The app the current route shows, undefined off an app page. It is held on to while
 * an update has removed the old container and not started the new one yet, so the page
 * keeps its log. An app that never resolved reads as missing.
 */
export function useRouteApp(): ComputedRef<App | undefined> {
  const route = useRoute();
  const store = useContainerStore();
  const path = () => (route.name === "/app/[...path]" ? String(route.params.path) : undefined);
  // The key found first for an address stays, as the address can come to mean another
  // app once two hosts share a name.
  let held: { path: string; key: string } | undefined;
  const last = useStickyEntity(
    () => {
      const at = path();
      if (at === undefined) return undefined;
      const app = (held?.path === at && store.appByKey(held.key)) || store.appAt(at);
      if (app) held = { path: at, key: app.key };
      return app && { ...app, containers: app.copies };
    },
    () => path() ?? "",
  );
  return last;
}
