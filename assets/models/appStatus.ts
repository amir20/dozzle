import { isStopped, lastTransition, type Container } from "@/models/Container";
import { baseContainerName } from "@/composable/containers/baseContainerName";
import { spansHosts, type App } from "@/models/appKey";

export type Trouble = "unhealthy" | "restarting" | "failed";

// What a container someone stopped leaves behind: Ctrl+C, SIGTERM and SIGKILL.
// shortcut: an out-of-memory kill is 137 too and goes unmarked, tell them apart once the page gets OOMKilled.
export const STOP_CODES = [130, 143, 137];

/** What is wrong with a container right now, going by its state, health and exit code alone. */
export function troubleOf(c: Pick<Container, "state" | "health" | "exitCode">): Trouble | undefined {
  if (c.state === "restarting") return "restarting";
  if (c.state === "exited" || c.state === "dead") {
    return c.exitCode && !STOP_CODES.includes(c.exitCode) ? "failed" : undefined;
  }
  return c.health === "unhealthy" ? "unhealthy" : undefined;
}

export interface AppStatus {
  /** The copy that speaks for the app: one in trouble, else a running one, the latest to change. */
  lead: Container;
  trouble?: Trouble;
  /** How many copies share that trouble. */
  count: number;
}

/** An app as lists name it: one copy goes by its own name, as on its page. */
export const appLabel = ({ name, copies }: Pick<App, "name" | "copies">) =>
  copies.length > 1 ? name : baseContainerName(copies[0].name);

/** The key without where it runs, the name and the kind of a workload: a project, stack or namespace. */
export const appProject = ({ key }: Pick<App, "key">) =>
  key
    .split("/")
    .slice(1, -1)
    .join("/")
    .replace(/~[^/]+/, "");

/** What a download is named after. A task's or pod's own name says nothing once an update replaced it. */
export const appFileName = (app: Pick<App, "key" | "name" | "copies">) =>
  app.copies.length > 1 || spansHosts(app.key)
    ? [appProject(app), app.name].filter(Boolean).join("/").replaceAll("/", "-")
    : appLabel(app);

export function troubleText(
  t: (key: string, values: Record<string, unknown>) => string,
  { trouble, lead, count }: AppStatus,
  { copies }: Pick<App, "copies">,
) {
  if (!trouble) return "";
  const text = t(`app-trouble.${trouble}`, { code: lead.exitCode });
  return copies.length > 1 ? `${count}/${copies.length} ${text}` : text;
}

export function appStatus({ key, copies }: Pick<App, "key" | "copies">): AppStatus {
  const newest = copies.reduce((a, b) => (b.created > a.created ? b : a));
  const someUp = copies.some((c) => !isStopped(c));
  // Swarm and Kubernetes keep the tasks they replaced, and how one of those ended says nothing about now.
  const isPast = (c: Container) => spansHosts(key) && isStopped(c) && (someUp || c !== newest);
  const troubleNow = (c: Container) => (isPast(c) ? undefined : troubleOf(c));

  // What is up and in trouble goes before what failed, which may have been long ago.
  const rank = (c: Container) => (troubleNow(c) ? 0 : 2) + (isStopped(c) ? 1 : 0);
  const lead = copies.reduce((a, b) => ((rank(b) - rank(a) || +lastTransition(a) - +lastTransition(b)) < 0 ? b : a));
  const trouble = troubleNow(lead);
  return { lead, trouble, count: trouble ? copies.filter((c) => troubleNow(c) === trouble).length : 0 };
}
