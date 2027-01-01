<script lang="ts" setup>
import type { Container } from "@/models/Container";
import { appHref, appKey, type App } from "@/models/appKey";
import { appOfRemoved } from "@/composable/containers/appForwarding";
import { baseContainerName, nameBeforeUpdate } from "@/composable/containers/baseContainerName";

const router = useRouter();
const route = useRoute();

const store = useContainerStore();
const { apps, containers, removedContainers, ready } = storeToRefs(store);
const { hosts } = useHosts();

/** What a name stands for. `ids` are what it adds to a merged view. */
type Target = { app?: App; ids: string[] };

const { name: nameParam, host, hostname, ...query } = route.query;
const onHost = (id: string) => (!host || id === host) && (!hostname || hosts.value[id]?.name === hostname);

const targetOf = (app: App): Target => ({ app, ids: app.copies.map((c) => c.id) });
const onlyApp = (matches: Container[]) => {
  const keys = new Set(matches.map(appKey));
  const app = keys.size === 1 ? store.appByKey([...keys][0]) : undefined;
  return app && targetOf(app);
};

/** The app that took over from a container by this name, going by the names and labels of those that run. */
function successor(name: string): Target | undefined {
  // <service>.<slot>.<task id>, or <service>.<node id>.<task id> for a global one.
  const task = /^(.+)\.(?:\d+|[a-z0-9]{25})\.[a-z0-9]{25}$/.exec(name);
  return onlyApp(
    containers.value.filter((c) => {
      const service = c.labels["com.docker.swarm.service.name"];
      // The next task may run on another node, so the host says nothing about it.
      if (service) return task ? service === task[1] : c.name === baseContainerName(name);
      return !task && onHost(c.host) && nameBeforeUpdate(c.name) === nameBeforeUpdate(name);
    }),
  );
}

async function resolve(name: string): Promise<Target | undefined> {
  const exact = containers.value
    .filter((c) => c.name === name && onHost(c.host))
    .sort((a, b) => b.startedAt.getTime() - a.startedAt.getTime())[0];
  if (exact) return { app: store.appByKey(appKey(exact)), ids: [exact.id] };

  const next = successor(name);
  if (next) return next;

  // The server sends these right after the containers, and never to a filtered user.
  await until(removedContainers).toMatch((list) => list.length > 0, { timeout: 500 });
  const gone = removedContainers.value.filter(
    (r) => nameBeforeUpdate(r.name) === nameBeforeUpdate(name) && onHost(r.host),
  );
  if (gone.length) {
    // The same name on two hosts can be two apps.
    if (new Set(gone.map((r) => r.host)).size > 1) return undefined;
    const last = gone.reduce((a, b) => (b.removedAt > a.removedAt ? b : a));
    const app = await appOfRemoved(last.id);
    return app && targetOf(app);
  }

  // An app's own name, such as a compose service, unless it could mean a container.
  if (containers.value.some((c) => c.name === name)) return undefined;
  const named = apps.value.filter((app) => app.name === name && app.copies.some((c) => onHost(c.host)));
  return named.length === 1 ? targetOf(named[0]) : undefined;
}

let left = false;
onBeforeUnmount(() => (left = true));

whenever(
  ready,
  async () => {
    const names = String(nameParam ?? "")
      .split(",")
      .map((n) => n.trim())
      .filter(Boolean);
    if (names.length === 0) {
      console.error(`Expected query parameter name to be set. Redirecting to /`);
      router.replace({ name: "/" });
      return;
    }

    const found = await Promise.all(names.map(resolve));
    if (left) return;
    names.forEach((name, i) => {
      if (found[i]) return;
      console.warn(
        `No containers found matching name=${name}${host ? ` host=${host}` : ""}${hostname ? ` hostname=${hostname}` : ""}`,
      );
    });
    const targets = found.filter((target) => !!target);
    const ids = [...new Set(targets.flatMap((target) => target.ids))];

    if (targets.length === 0) {
      console.error(`No containers found. Redirecting to /`);
      router.replace({ name: "/" });
    } else if (new Set(targets.map(({ app, ids }) => app?.key ?? ids[0])).size > 1) {
      router.replace({ name: "/merged/[ids]", params: { ids: ids.join(",") } });
    } else if (targets[0].app) {
      router.replace({ path: appHref(targets[0].app.path), query });
    } else {
      router.replace({ name: "/container/[id]", params: { id: ids[0] } });
    }
  },
  { immediate: true, once: true },
);
</script>
<template></template>
