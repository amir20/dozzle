import type { Container } from "@/models/Container";
import { appHref, appKey } from "@/models/appKey";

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
  function go(path: string) {
    leaving.value = id.value;
    // A moment in the old container's log means nothing in the new one's.
    router.replace(live ? { path, query: route.query, hash: route.hash } : { path });
  }

  // Loaded cold: the router could not know the containers yet when it opened this page.
  whenever(
    ready,
    () => {
      const path = live && store.soleCopyRoute(id.value);
      if (path) go(path);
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
    (path) => go(appHref(path)),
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
      let app;
      try {
        const response = await fetch(withBase(`/api/containers/${encodeURIComponent(asked)}/app`));
        if (response.ok) app = store.appByKey((await response.json()).app);
      } catch (e) {
        console.warn("Could not look up the app of a removed container", e);
      }
      if (id.value !== asked) return;
      if (app) go(appHref(app.path));
      else answered.value = asked;
    },
    { immediate: true },
  );

  return {
    forwarding: computed(() => leaving.value === id.value || (unknown.value && answered.value !== id.value)),
  };
}
