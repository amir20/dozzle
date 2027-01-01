import type { App } from "@/models/appKey";
import type { Container } from "@/models/Container";
import { appKey } from "@/models/appKey";
import { showAllContainers } from "@/stores/settings";

// How many containers the past of a group is read from. Each page older reads all of them from
// disk, four at a time.
// shortcut: past it the ones replaced longest ago are left out. What runs is always read.
const MAX_READ = 100;

/** What a group's page knows of it. */
type Members = Pick<NonNullable<App["group"]>, "stream" | "icon" | "hosts" | "whole"> & {
  name: string;
  /** The ones its stream sends lines of. */
  containers: Container[];
  /** Stays the same while containers are added and taken out by hand. */
  key?: string;
  /** Which stopped containers of the same apps are its past. All of them when unset. */
  holds?: (c: Container) => boolean;
};

/** Reads like an app's page does, with the containers its apps have replaced as its past. */
function asApp(
  { name, containers, key, holds, ...group }: Members,
  href: string,
  find: (key: string) => App | undefined,
) {
  const shown = new Set(containers.map((c) => c.id));
  const apps = [...new Set(containers.map(appKey))].map(find).filter((a) => !!a);
  const replaced = apps
    .flatMap((a) => a.all)
    .filter((c) => !shown.has(c.id) && c.state !== "running")
    .filter((c) => (!group.hosts || group.hosts.has(c.host)) && (holds?.(c) ?? true))
    .sort((a, b) => b.finishedAt.getTime() - a.finishedAt.getTime())
    .slice(0, Math.max(0, MAX_READ - containers.length));
  const all = [...containers, ...replaced];
  const kept = new Set(all);
  const inGroup = (c: Container) => kept.has(c);
  return {
    key: key ?? href,
    path: href,
    name,
    copies: containers,
    all,
    group: {
      ...group,
      href,
      apps: apps.map((a) => ({ ...a, copies: a.copies.filter(inGroup), all: a.all.filter(inGroup) })),
    },
  } satisfies App;
}

/** The group the current route shows, held on to while its containers stop and restart. */
export function useLogGroup(members: () => Members | undefined): ComputedRef<App | undefined> {
  const route = useRoute();
  const store = useContainerStore();
  const held = useStickyEntity(members, () => route.path);
  return computed(() => held.value && asApp(held.value, route.path, store.appByKey));
}

/** The stream of every container with a label. It follows "Show stopped containers", as the Swarm and Kubernetes tabs do. */
export const labelStream = (label: string, value: string) =>
  `/api/labels/${label}:${value}/logs/stream${showAllContainers.value ? "?all=1" : ""}`;
