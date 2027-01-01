import { isStopped, type Container } from "@/models/Container";
import { spansHosts, type App } from "@/models/appKey";
import { appLabel, appStatus } from "@/models/appStatus";
import { baseContainerName } from "@/composable/containers/baseContainerName";

/** An app as one host's list shows it. */
export interface AppRow {
  app: App;
  label: string;
  /** How many copies the app runs, those on other hosts included. */
  count: number;
  /** The copy on this host that speaks for it. */
  lead: Container;
  /** The names its containers go by, which its removed copies went by too. */
  names: string[];
  /** Its containers on this host that the list is asked to show. */
  visible: Container[];
  /** The stopped ones an update left behind, which are not copies of it. */
  past: Container[];
}

export function appRows(apps: App[], host: string | null, stopped: boolean): AppRow[] {
  return apps.flatMap((app) => {
    const visible = app.all.filter((c) => c.host === host && (stopped || !isStopped(c)));
    if (!visible.length) return [];
    // Asked for stopped containers, a service counts every task Swarm still lists.
    const running = spansHosts(app.key) ? app.copies.filter((c) => !isStopped(c)) : [];
    const copies = running.length ? running : app.copies;
    const own = copies.filter((c) => c.host === host);
    const here = own.length ? own : visible;
    return {
      app,
      label: appLabel({ name: app.name, copies }),
      count: copies.length,
      lead: appStatus({ key: app.key, copies: here }).lead,
      names: [...new Set(app.all.map((c) => baseContainerName(c.name)))],
      visible,
      past: visible.filter((c) => isStopped(c) && !here.some(({ id }) => id === c.id)),
    };
  });
}

const runs = ({ visible }: AppRow) => visible.some((c) => !isStopped(c));
/** What runs first, by name: a container between two restarts keeps its place. */
export const byRunningThenLabel = (a: AppRow, b: AppRow) =>
  Number(runs(b)) - Number(runs(a)) || a.label.localeCompare(b.label);

/** The row as it reads outside its project's group, where two projects can both have a `web`. */
export function withProject(row: AppRow): AppRow {
  const { name, namespace } = row.lead;
  return namespace && row.label !== baseContainerName(name) ? { ...row, label: `${namespace}/${row.label}` } : row;
}

/** The one app a workload's containers make up. A pod with several containers holds several apps, and has none. */
export function soleApp(containers: Container[], appOf: (c: Container) => App | undefined): App | undefined {
  const [app, ...others] = new Set(containers.map(appOf));
  const ids = new Set(containers.map((c) => c.id));
  return others.length === 0 && app?.copies.every((c) => ids.has(c.id)) ? app : undefined;
}
