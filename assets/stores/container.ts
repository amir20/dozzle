import { acceptHMRUpdate, defineStore } from "pinia";
import { Ref, UnwrapNestedRefs } from "vue";
import type { ContainerHealth, ContainerJson, ContainerStat } from "@/types/Container";
import type { ContainerUpdate } from "@/models/ContainerUpdate";
import type { RemovedContainer } from "@/types/generated/container";
import type { AutoPruneRun } from "@/composable/setup/setup";
import { Container, isStopped } from "@/models/Container";
import { appHref, appKey, findApp, groupApps, type App } from "@/models/appKey";
import i18n from "@/modules/i18n";
import { typedEvents } from "@/utils/events";
import { Host, HostMetrics } from "./hosts";
import { sessionHost } from "@/composable/app/storage";
import { fetchRemoved } from "@/composable/containers/removedHistory";

const { showToast, removeToast } = useToast();
const { hosts, updateHost, updateHostMetrics, removeHost } = useHosts();
const { markStale } = useStaleUI();
// @ts-ignore
const { t } = i18n.global;

// Matches updateFeedLimit in internal/web/update_feed.go.
const MAX_RECENT_UPDATES = 20;
// The server gives 50 a page. shortcut: stops at 500 updates of one container name, raise it if anyone scrolls that far.
const MAX_REMOVED_PAGES = 10;
const REMOVED_FRESH_MS = 60_000;
// How long a tab is out of sight before it lets go of the events stream.
const HIDDEN_CLOSE_MS = 60_000;
const updateKey = (u: ContainerUpdate) => `${u.host}/${u.newId}/${u.at}`;

// What /api/events/stream sends, by event name.
type EventsStream = {
  "server-version": { version: string };
  "containers-changed": ContainerJson[];
  // a live stat always names its container; only buffered points drop the id
  "container-stat": ContainerStat & { id: string };
  "container-event": { actorId: string; name: string; time: string; actorAttributes?: Record<string, string> };
  "container-updated": ContainerJson;
  "container-update": ContainerUpdate;
  // null when there is nothing to show, which drops a row from before a reconnect.
  "auto-prune": AutoPruneRun | null;
  "update-host": Host;
  "host-metrics": HostMetrics;
  "container-health": { actorId: string; health: ContainerHealth };
  // Every container removed in the last day, newest first, resent whole on each change.
  "removed-containers": RemovedContainer[];
};

export const useContainerStore = defineStore("container", () => {
  const containers: Ref<Container[]> = ref([]);
  containers.value = (config.containers ?? []).map(Container.fromJSON);

  // The updates Dozzle made lately, newest first, for the megaphone. The server keeps them
  // in memory and replays the recent ones on every connect, so a reconnect sends ones
  // already here; they are keyed on what an update is unique by.
  const recentUpdates = ref<ContainerUpdate[]>([]);
  // The last scheduled clean up, sent only when it is recent and did something.
  const lastAutoPrune = ref<AutoPruneRun>();
  // What the server remembers of containers removed lately, so their page and the
  // sidebar can still name them. Never sent to a label-restricted user.
  const removedContainers = ref<RemovedContainer[]>([]);

  let es: EventSource | null = null;
  // True once the stream has sent its first list, and never false again: views gate their
  // mount on it, so dropping it on a reconnect tore every open one down. The list that came
  // with the page does not count, as something missing from it may still turn up.
  const ready = ref(false);
  // Set from open until the list the server sends on connect has landed. That list
  // covers every host, so it is reconciled as the whole world, and what it carries is
  // a replay rather than news, so nothing in it is flagged as new.
  let replaying = false;

  const allContainersById = computed(() =>
    containers.value.reduce(
      (acc, container) => {
        acc[container.id] = container;
        return acc;
      },
      {} as Record<string, Container>,
    ),
  );

  const visibleContainers = computed(() => {
    // A destroyed container lingers as "deleted" until the next list covering its host
    // drops it (see updateContainers), so leave it out of what is shown and counted.
    const filter = showAllContainers.value ? (c: Container) => c.state !== "deleted" : (c: Container) => !isStopped(c);
    return containers.value.filter(filter);
  });

  const hostName = (id: string) => hosts.value[id]?.name;
  const apps = computed(() =>
    groupApps(containers.value as Container[], { hostName, stopped: showAllContainers.value }),
  );
  const appsByKey = computed(() => new Map(apps.value.map((app) => [app.key, app])));
  const appAt = (path: string): App | undefined => findApp(apps.value, path, hostName);
  const appByKey = (key: string): App | undefined => appsByKey.value.get(key);
  /** Where a container opens: the page of its app. */
  const appRoute = (container: Container) => appHref(appByKey(appKey(container))?.path ?? appKey(container));
  /**
   * Where `/container/<id>` goes on to: the app this container is the only copy of. One
   * copy of several keeps its own page, and so does a stopped one the app has moved past.
   */
  const soleCopyRoute = (id: string) => {
    const container = allContainersById.value[id];
    const app = container && appByKey(appKey(container as Container));
    return app?.copies.length === 1 && app.copies[0].id === id ? appHref(app.path) : undefined;
  };

  let errorTimer: ReturnType<typeof setTimeout> | null = null;
  // Set when the stream has been down long enough to tell the user (the same moment
  // the toast below appears), so the logo can show it too.
  const disconnected = ref(false);

  // the server heartbeats every 20s, so three misses means the connection is gone even if
  // the browser still calls it OPEN
  const reconnect = useSseReconnect({
    connect: () => connect(),
    source: () => es,
    staleAfter: 60_000,
    onClosed: checkSession,
  });

  // Counted on open rather than in connect(): the browser reconnects an EventSource on
  // its own too, and those never go through connect().
  let openedBefore = false;
  function connect() {
    es?.close();
    es = new EventSource(withBase("/api/events/stream"));
    const on = typedEvents<EventsStream>(es);
    es.addEventListener("error", (e) => {
      reconnect.onError();
      // the browser retries on its own while CONNECTING; give it a few goes before saying
      // anything, since a single hiccup resolves itself well inside this window
      if (errorTimer === null && es?.readyState !== EventSource.OPEN) {
        errorTimer = setTimeout(() => {
          errorTimer = null;
          disconnected.value = true;
          showToast(
            {
              id: "events-stream",
              message: t("error.events-stream.message"),
              title: t("error.events-stream.title"),
              type: "error",
            },
            { once: true },
          );
        }, 10000);
      }
    });

    es.addEventListener("ping", () => reconnect.onActivity());

    on("server-version", ({ version }) => {
      if (version !== config.version) {
        markStale();
      }
    });

    on("containers-changed", (payload) => {
      updateContainers(payload, replaying);
      replaying = false;
      ready.value = true;
      // the load-time notice below may have fired against a slow first list; the
      // containers are here now, so it no longer describes anything
      removeToast("events-timeout");
    });
    on("container-stat", (stat) => {
      const container = allContainersById.value[stat.id] as unknown as UnwrapNestedRefs<Container>;
      if (container) {
        const { id, ...rest } = stat;
        container.updateStat(rest);
      }
    });
    on("container-event", (event) => {
      const container = allContainersById.value[event.actorId];
      if (container) {
        switch (event.name) {
          case "die":
            // Docker says so when it starts the container again by itself.
            container.state = event.actorAttributes?.restarting === "true" ? "restarting" : "exited";
            container.finishedAt = new Date(event.time);
            container.exitCode = Number(event.actorAttributes?.exitCode ?? 0);
            container.health = undefined;
            break;
          case "stop":
            // Stopped while it waited to be started again: no other die follows.
            if (container.state === "restarting") container.state = "exited";
            break;
          case "destroy":
            container.state = "deleted";
            break;
          case "pause":
            container.state = "paused";
            break;
          case "unpause":
            container.state = "running";
            break;
        }
      }
    });

    on("container-updated", (container) => {
      const existing = allContainersById.value[container.id];
      existing?.applyJSON(container, { whole: true });
    });

    on("container-update", addRecentUpdate);

    on("auto-prune", (run) => (lastAutoPrune.value = run ?? undefined));

    on("removed-containers", (list) => (removedContainers.value = list ?? []));

    on("update-host", (host) => {
      if (host.removed) {
        removeHost(host.id, host.endpoint);
        // The sidebar would stay on a host that no longer exists, with no way back.
        if (sessionHost.value === host.id || sessionHost.value === host.endpoint) sessionHost.value = null;
        // As a destroyed one, so that lines already on screen keep the name of their container.
        for (const c of containers.value) if (c.host === host.id) c.state = "deleted";
        return;
      }
      updateHost(host);
    });

    on("host-metrics", updateHostMetrics);

    on("container-health", (event) => {
      const container = allContainersById.value[event.actorId];
      if (container) {
        container.health = event.health;
      }
    });

    es.onopen = () => {
      if (openedBefore) trackUsage("stream.reconnect");
      openedBefore = true;
      reconnect.onOpen();
      disconnected.value = false;
      if (errorTimer !== null) {
        clearTimeout(errorTimer);
        errorTimer = null;
      }
      removeToast("events-stream");
      // EventSource reconnects on its own without going through connect(), and the server
      // replays the full list on every connect. The containers already here are kept and
      // reconciled against that list: emptying the store first unmounted every open log
      // view, and the remount came back with its scroll, older pages and stream gone.
      replaying = true;
    };
  }

  connect();

  // Over plain HTTP all tabs share the browser's six connections, and each holds one for
  // this stream and one for its log, so a few left open kept the next tab from loading.
  const visibility = useDocumentVisibility();
  watch(
    visibility,
    (now, _, onCleanup) => {
      if (now !== "hidden") return;
      const timer = setTimeout(() => {
        reconnect.close();
        // Opening it again is no lost connection.
        openedBefore = false;
      }, HIDDEN_CLOSE_MS);
      onCleanup(() => clearTimeout(timer));
    },
    { immediate: true },
  );

  (async function () {
    try {
      await until(ready).toBe(true, { timeout: 8000, throwOnTimeout: true });
    } catch (e) {
      showToast(
        {
          id: "events-timeout",
          message: t("error.events-timeout.message"),
          title: t("error.events-timeout.title"),
          type: "error",
        },
        { once: true },
      );
    }
  })();

  const updateContainers = (containersPayload: ContainerJson[], full = false) => {
    const flagNew = ready.value && !full;
    const existingContainers = containersPayload.filter((c) => allContainersById.value[c.id]);
    const newContainers = containersPayload.filter((c) => !allContainersById.value[c.id]);

    existingContainers.forEach((c) => {
      const existing = allContainersById.value[c.id];
      // A crash loop starting its next run is not news.
      if (flagNew && isStopped(existing) && c.state === "running") {
        existing.isNew = true;
      }
      // A start reaches here as a re-list, with no event of its own, so this is the
      // only place a restarted container learns when its new run began.
      existing.applyJSON(c, { replay: full });
    });

    const mapped = newContainers.map((c) => {
      const container = Container.fromJSON(c);
      if (flagNew) {
        container.isNew = true;
      }
      return container;
    });

    // `containers-changed` is the authoritative list for every host it names, so a
    // container of a named host that is missing from it is gone and is dropped here.
    // Nothing else ever removed one: `destroy` only marks the container "deleted", and
    // a container that disappears while the tab is asleep raises no event at all. A tab
    // left open on a host with any churn therefore held every container it had ever
    // seen, each keeping its own stats window -- 3.7 KB for one that lived ten seconds,
    // 24.8 KB once it has filled the window. A day of CI on one host ran to hundreds of
    // megabytes that only a reload freed.
    //
    // Scoped by host, never wholesale, except for the payload sent on connect, which is
    // the only one that covers every host. That one also drops hosts it no longer names
    // (gone, unreachable, or emptied while the tab was disconnected). The others are one
    // host's list after a start, a rename, or a stale-host repair, and treating one of
    // those as the whole world would drop every other host.
    const listedHosts = new Set(containersPayload.map((c) => c.host));
    const stillListed = new Set(containersPayload.map((c) => c.id));
    const kept = containers.value.filter((c) => stillListed.has(c.id) || (!full && !listedHosts.has(c.host)));

    containers.value = [...kept, ...mapped];
  };

  const currentContainer = (id: Ref<string>) => computed(() => allContainersById.value[id.value]);

  const containerNames = computed(() =>
    containers.value.reduce(
      (acc, container) => {
        acc[container.id] = container.name;
        return acc;
      },
      {} as Record<string, string>,
    ),
  );

  const findContainerById = (id: string) => allContainersById.value[id];

  // Records Cloud listed past this server's own day (menus, sidebar, search), so a page
  // opened from one still knows what it opened when Cloud holds no lines for it.
  const cloudRemoved = shallowRef(new Map<string, RemovedContainer>());
  const rememberRemoved = (records: RemovedContainer[]) => {
    if (!records.length) return;
    const next = new Map(cloudRemoved.value);
    for (const r of records) next.set(r.id, r);
    cloudRemoved.value = next;
  };
  // A name's menu and its log both want Cloud's records, so they share one answer for a while.
  const askedRemoved = new Map<string, Promise<void>>();
  const askRemoved = (name: string) => {
    let asked = askedRemoved.get(name);
    if (!asked) {
      asked = readRemoved(name);
      askedRemoved.set(name, asked);
      const forget = () => askedRemoved.delete(name);
      asked.then(() => setTimeout(forget, REMOVED_FRESH_MS), forget);
    }
    return asked;
  };
  async function readRemoved(name: string) {
    let before: number | undefined;
    for (let page = 0; page < MAX_REMOVED_PAGES; page++) {
      const got = await fetchRemoved({ name, before });
      rememberRemoved(got.containers);
      if (!(before = got.nextBefore)) return;
    }
  }
  const removedById = (id: Ref<string>) =>
    computed(() => removedContainers.value.find((c) => c.id === id.value) ?? cloudRemoved.value.get(id.value));

  const containersByHost = computed(() =>
    containers.value.reduce(
      (acc, container) => {
        if (!acc[container.host]) {
          acc[container.host] = [];
        }
        acc[container.host].push(container);
        return acc;
      },
      {} as Record<string, Container[]>,
    ),
  );

  function addRecentUpdate(update: ContainerUpdate) {
    const key = updateKey(update);
    if (recentUpdates.value.some((u) => updateKey(u) === key)) return;
    recentUpdates.value = [update, ...recentUpdates.value]
      .sort((a, b) => Date.parse(b.at) - Date.parse(a.at))
      .slice(0, MAX_RECENT_UPDATES);
  }

  return {
    containers,
    recentUpdates,
    lastAutoPrune,
    removedContainers,
    removedById,
    rememberRemoved,
    askRemoved,
    cloudRemoved,
    allContainersById,
    apps,
    appAt,
    appByKey,
    appRoute,
    soleCopyRoute,
    containersByHost,
    visibleContainers,
    currentContainer,
    findContainerById,
    containerNames,
    ready,
    disconnected,
  };
});

if (import.meta.hot) {
  import.meta.hot.accept(acceptHMRUpdate(useContainerStore, import.meta.hot));
}
