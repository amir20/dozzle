import type { LastVisit } from "./lastVisit";
import type { LogContext } from "./logContext";
import type { LogHistogram } from "./logHistogram";
import type { RemovedContainer } from "@/types/generated/container";
import type { Container } from "@/models/Container";
import { type App, spansHosts } from "@/models/appKey";
import { baseContainerName } from "@/composable/containers/baseContainerName";

export type Deploy = {
  at: number;
  from: string;
  to: string;
  name?: string;
  /** The reader left its app out of the log. */
  hidden?: boolean;
};

/** What an app's page holds on to while its log is opened on one moment after another. */
export type AppPage = {
  /** The lines over everything available. Undefined while counting. */
  volume: Ref<LogHistogram | undefined>;
  /** Nothing can count them. */
  hidden: Ref<boolean>;
  /** The end of the week the volume strip shows, while that is not the newest. */
  weekTo: Ref<number | undefined>;
  /** What the counts go up to. */
  now: Ref<Date>;
  /** When the oldest container still here was created. */
  oldest: Ref<number>;
  past: Ref<RemovedContainer[]>;
  /** When the removed containers first logged, which only Dozzle Cloud knows. */
  starts: Ref<Map<string, number> | undefined>;
  /** When an update replaced a container, oldest first. Among several apps with whose it was. */
  deploys: Ref<Deploy[]>;
  filters?: Pick<LogContext, "streamConfig" | "levels">;
  /** The copies the reader left out of the log, by `copyName`. */
  hiddenCopies: Ref<ReadonlySet<string>>;
  /** Their containers, as `hiddenContainers` has them. */
  hiddenIds: Ref<ReadonlySet<string>>;
  /** The time of the line the log opened on, which can be well after the moment asked for. */
  landed: Ref<number | undefined>;
  /** Where the reader left off. Not for a group. */
  visit?: LastVisit;
};

/** What a copy goes by: its name, which the container that replaces it takes over, or its id when copies share one. */
export function copyName(app: App, container: Container): string {
  const shared = new Set(app.copies.map((c) => baseContainerName(c.name))).size < app.copies.length;
  return shared ? container.id : baseContainerName(container.name);
}

/** The containers left out of the log, with the removed ones they took over from. None when that would leave nothing in it, as when the copies shown are gone. */
export function hiddenContainers(app: App, hidden: ReadonlySet<string>, past: RemovedContainer[] = []): Set<string> {
  if (hidden.size === 0) return new Set();
  const isHidden = (c: Container) => hidden.has(copyName(app, c));
  // While an update swaps the only one shown, it is not among the copies. Swarm and Kubernetes
  // also list the ones gone for good, which show nothing.
  const left = spansHosts(app.key) ? app.copies : app.all;
  if (left.every(isHidden)) return new Set();
  const gone = past.filter((r) => hidden.has(baseContainerName(r.name)));
  return new Set([...app.all.filter(isHidden), ...gone].map((c) => c.id));
}

export const appPageKey = Symbol("appPage") as InjectionKey<AppPage>;
