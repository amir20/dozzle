import { isStopped, lastTransition, type Container } from "@/models/Container";
import { spansHosts, type App } from "@/models/appKey";

export type Trouble = "unhealthy" | "restarting" | "failed";

// What a plain `docker stop` leaves behind: SIGKILL and SIGTERM.
// shortcut: an out-of-memory kill is 137 too and goes unmarked, tell them apart once the page gets OOMKilled.
const STOP_CODES = [137, 143];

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

export function appStatus({ key, copies }: Pick<App, "key" | "copies">): AppStatus {
  const newest = copies.reduce((a, b) => (b.created > a.created ? b : a));
  const someUp = copies.some((c) => !isStopped(c));
  // Swarm and Kubernetes keep the tasks they replaced, and how one of those ended says nothing about now.
  const isPast = (c: Container) => spansHosts(key) && isStopped(c) && (someUp || c !== newest);
  const troubleNow = (c: Container) => (isPast(c) ? undefined : troubleOf(c));

  const rank = (c: Container) => (troubleNow(c) ? 0 : isStopped(c) ? 2 : 1);
  const lead = copies.reduce((a, b) => ((rank(b) - rank(a) || +lastTransition(a) - +lastTransition(b)) < 0 ? b : a));
  const trouble = troubleNow(lead);
  return { lead, trouble, count: trouble ? copies.filter((c) => troubleNow(c) === trouble).length : 0 };
}
