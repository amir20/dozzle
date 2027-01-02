import type { Component } from "vue";
import { isStopped, type Container } from "@/models/Container";
import { nameBeforeUpdate } from "@/composable/containers/baseContainerName";

type Keyed = Pick<Container, "id" | "name" | "host" | "labels">;

/**
 * Names the app a container is a copy of, which outlives every container that runs it.
 * shortcut: a service of the same name on two separate swarms is one app, tell them apart once hosts send their cluster id.
 * The server works out the same key in internal/container/app_key.go; app_key_cases.json
 * holds both to it.
 */
export function appKey({ id, name, host, labels }: Keyed): string {
  const swarmService = labels["com.docker.swarm.service.name"];
  if (swarmService) {
    const stack = labels["com.docker.stack.namespace"];
    if (!stack) return `swarm/${swarmService}`;
    return `swarm/${stack}/${swarmService.startsWith(`${stack}_`) ? swarmService.slice(stack.length + 1) : swarmService}`;
  }
  const kind = labels["@k8s.workload.kind"];
  if (kind) {
    const workload = labels["@k8s.workload.name"] ?? "";
    const inPod = id.slice(id.lastIndexOf(":") + 1);
    const key = `k8s/${labels["@k8s.namespace"] ?? ""}/${workload}~${kind.toLowerCase()}`;
    return inPod === workload ? key : `${key}/${inPod}`;
  }
  const project = labels["com.docker.compose.project"];
  const service = labels["com.docker.compose.service"];
  const oneoff = labels["com.docker.compose.oneoff"]?.toLowerCase() === "true";
  if (project && service && !oneoff) return `${host}/${project}/${service}`;
  return `${host}/${nameBeforeUpdate(name.replace(/^\//, ""))}`;
}

/** Whether an app runs on any node, where a stopped task or pod is the past rather than a copy. */
export const spansHosts = (key: string) => key.startsWith("swarm/") || key.startsWith("k8s/");

/** The key as a person reads it: the host by name, and a workload without its kind. */
function shortPath(key: string, hostName: (id: string) => string | undefined): string {
  if (key.startsWith("k8s/")) return key.replace(/~[^/]+/, "");
  if (key.startsWith("swarm/")) return key;
  const slash = key.indexOf("/");
  const host = key.slice(0, slash);
  return (hostName(host) || host) + key.slice(slash);
}

export interface App {
  key: string;
  /** What follows /app/ in its address. The key itself when two apps would share the short form. */
  path: string;
  name: string;
  /** The copies to show and count, without one an update is only now putting in or taking away. */
  copies: Container[];
  /** Every container of the app that still exists, so the log can go back past an update. */
  all: Container[];
  /** Set when this is several apps read as one log: a stack, a host, containers picked by hand. */
  group?: {
    /** The apps in it, each with only its containers that are. */
    apps: App[];
    /** Where its live lines come from. */
    stream: string;
    /** Its own address. */
    href: string;
    icon: Component;
    /** The only hosts it is about. Unset when the host plays no part. */
    hosts?: ReadonlySet<string>;
    /** It is one service or workload, which can be scaled or restarted as a whole. */
    whole?: boolean;
  };
}

/** The newest task of each slot, or of each node for a service that runs on every one: that is where they all have the service's name. */
function lastOfEachSlot(tasks: Container[]): Container[] {
  const slot = (c: Container) =>
    c.name === c.labels["com.docker.swarm.service.name"] ? `${c.name}@${c.host}` : c.name;
  return [...Map.groupBy(tasks, slot).values()].map((runs) => runs.reduce((a, b) => (b.created > a.created ? b : a)));
}

const isSwapping = (c: Container) => c.state === "created" || nameBeforeUpdate(c.name) !== c.name;

/**
 * Every app the containers make up. Swarm and Kubernetes keep the tasks and pods an
 * update replaced, so a stopped one there is the past rather than a copy, unless
 * nothing of the app runs or `stopped` asks for them.
 */
export function groupApps(
  containers: Container[],
  { hostName, stopped = false }: { hostName: (id: string) => string | undefined; stopped?: boolean },
): App[] {
  const byKey = new Map<string, Container[]>();
  for (const c of containers) {
    if (c.state === "deleted") continue;
    const key = appKey(c);
    byKey.set(key, [...(byKey.get(key) ?? []), c]);
  }

  const shared = new Map<string, number>();
  for (const key of byKey.keys()) {
    const short = shortPath(key, hostName);
    shared.set(short, (shared.get(short) ?? 0) + 1);
  }

  return [...byKey].map(([key, all]) => {
    const short = shortPath(key, hostName);
    // One waiting between two crashes is a copy too, and the one to hear about.
    const running = spansHosts(key) && !stopped ? all.filter((c) => !isStopped(c)) : all;
    // With nothing running, as between two runs of a crash loop, what each slot ran last stands for the app.
    const live = running.length ? running : key.startsWith("swarm/") ? lastOfEachSlot(all) : all;
    // A swarm task's name always carries its task id, so only its state says it is new.
    const settled = live.filter((c) => (spansHosts(key) ? c.state !== "created" : !isSwapping(c)));
    return {
      key,
      path: shared.get(short) === 1 ? short : key,
      name: short.slice(short.lastIndexOf("/") + 1),
      copies: settled.length ? settled : live,
      all,
    };
  });
}

/** The app at an address, by its key first: a short form can come to be shared later. */
export function findApp(apps: App[], path: string, hostName: (id: string) => string | undefined): App | undefined {
  return apps.find((a) => a.key === path) ?? apps.find((a) => shortPath(a.key, hostName) === path);
}

export const appHref = (path: string) => `/app/${path.split("/").map(encodeURIComponent).join("/")}`;
