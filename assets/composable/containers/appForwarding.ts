import type { Container } from "@/models/Container";
import type { LocationQuery, RouteLocationRaw } from "vue-router";
import { appHref, appKey } from "@/models/appKey";
import { parseRange } from "@/composable/logs/timeRange";

/** Where a link to a moment in a container's log goes on to: the same moment on its app's page. */
export function momentRoute(id: string, datetime: string, query: LocationQuery): RouteLocationRaw | undefined {
  // A range with an end is a slice of its own.
  if (parseRange(datetime, query.until)) return undefined;
  const { until: _, ...rest } = query;
  const store = useContainerStore();
  const container = store.findContainerById(id);
  const app = container && store.appByKey(appKey(container));
  if (!app?.all.some((c) => c.id === id)) return undefined;
  return { path: appHref(app.path), query: { ...rest, at: datetime } };
}

/** The app a container that is gone belonged to, if it still exists and the user may see it. */
export async function appOfRemoved(id: string) {
  const store = useContainerStore();
  try {
    const response = await fetch(withBase(`/api/containers/${encodeURIComponent(id)}/app`));
    if (response.ok) return store.appByKey((await response.json()).app);
  } catch (e) {
    console.warn("Could not look up the app of a removed container", e);
  }
}

/**
 * Takes an address from before apps, as of a Swarm service, on to the app when every
 * container it `holds` is of one app and the app has no other. True while it does.
 */
export function useForwardToApp(holds: (c: Container) => boolean) {
  const store = useContainerStore();
  const { ready, apps } = storeToRefs(store);
  const route = useRoute();
  const router = useRouter();
  const target = computed(() => {
    if (!ready.value) return undefined;
    const [app, ...others] = apps.value.filter((a) => a.all.some(holds));
    return app && others.length === 0 && app.all.every(holds) ? appHref(app.path) : undefined;
  });
  whenever(target, (path) => router.replace({ path, query: route.query, hash: route.hash }), { immediate: true });
  return computed(() => !!target.value);
}

/**
 * Takes a link by container id on to the app, when the container is gone or is all
 * there is of the app. `forwarding` is true while the answer is on its way, so the
 * page shows nothing rather than a view it is about to leave.
 */
export function useAppForwarding(id: Ref<string>, removedMode: Ref<"cloud" | "local" | undefined>) {
  const store = useContainerStore();
  const { ready } = storeToRefs(store);
  const current = store.currentContainer(id);
  const route = useRoute();
  const router = useRouter();
  const live = route.name === "/container/[id]";
  // A removed row clicked in Dozzle asks how that container ended. A link opened from
  // somewhere else asks for the app. The page is reused from one container to the next.
  const fromOutside = computed(() => id.value && !window.history.state?.back);

  const leaving = ref<string>();
  function go(to: RouteLocationRaw) {
    leaving.value = id.value;
    router.replace(to);
  }
  // A moment in the old container's log means nothing in the new one's.
  const toApp = (path: string) => (live ? { path, query: route.query, hash: route.hash } : { path });

  // Loaded cold: the router could not know the containers yet when it opened this page.
  whenever(
    ready,
    () => {
      if (route.name === "/container/[id].time.[datetime]") {
        const to = momentRoute(id.value, route.params.datetime, route.query);
        if (to) go(to);
        return;
      }
      const path = store.soleCopyRoute(id.value);
      if (path) go(toApp(path));
    },
    { immediate: true },
  );

  // Watched it run, then an update took it away: on to what replaced it.
  const lastRunning = shallowRef<Container>();
  watch(
    () => [current.value, current.value?.state] as const,
    ([container, state]) => {
      if (container && state === "running") lastRunning.value = container;
    },
    { immediate: true },
  );
  whenever(
    () => {
      if (!live || lastRunning.value?.id !== id.value) return undefined;
      if (current.value && current.value.state !== "deleted") return undefined;
      return store.appByKey(appKey(lastRunning.value))?.path;
    },
    (path) => go(toApp(appHref(path))),
  );

  const answered = ref<string>();
  const unknown = computed(
    () =>
      ready.value &&
      !current.value &&
      lastRunning.value?.id !== id.value &&
      (removedMode.value === undefined || (removedMode.value === "local" && fromOutside.value)),
  );
  watch(
    [unknown, id],
    async ([isUnknown, asked]) => {
      if (!isUnknown || answered.value === asked) return;
      const app = await appOfRemoved(asked);
      if (id.value !== asked) return;
      if (app) go(toApp(appHref(app.path)));
      else answered.value = asked;
    },
    { immediate: true },
  );

  return {
    forwarding: computed(() => leaving.value === id.value || (unknown.value && answered.value !== id.value)),
  };
}
