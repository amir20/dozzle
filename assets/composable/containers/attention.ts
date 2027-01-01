import { lastTransition, type Container } from "@/models/Container";
import type { App } from "@/models/appKey";
import { appStatus, type AppStatus, type Trouble } from "@/models/appStatus";
import { hostDrives, type Host } from "@/stores/hosts";

export type Attention =
  | ({ kind: "app"; key: string; app: App } & AppStatus)
  | { kind: "disk"; key: string; host: Host; drive?: string; percent: number };

// A container that failed and was left there is old news, so it doesn't stay on the home page for good.
const FAILED_FOR = 7 * 24 * 60 * 60 * 1000;
// Where the host card turns its disk bar red.
const DISK_FULL = 90;

// How long a container has to stay up before its crash loop counts as over.
const STEADY_AFTER = 60 * 1000;

/**
 * What is broken right now: apps in trouble, the latest to change first, then hosts whose disk is nearly full.
 * `looping` holds the ids of containers seen restarting, and is kept up to date here. Such a container runs for a
 * moment between two crashes, and without it its row would come and go each time.
 */
export function attention(apps: App[], hosts: Host[], now = Date.now(), looping = new Set<string>()): Attention[] {
  const statusOf = (app: App): AppStatus => {
    const status = appStatus(app);
    if (status.trouble === "restarting") looping.add(status.lead.id);
    if (status.trouble) return status;
    const between = app.copies.filter((c) => looping.has(c.id) && c.state === "running");
    const lead = between.find((c) => now - +c.startedAt < STEADY_AFTER);
    between.forEach((c) => c !== lead && looping.delete(c.id));
    return lead ? { lead, trouble: "restarting", count: 1 } : status;
  };
  // One in a crash loop changes all the time, so those hold their place by name.
  const changedAt = ({ trouble, lead }: { trouble?: Trouble; lead: Container }) =>
    trouble === "restarting" ? Infinity : +lastTransition(lead);

  const troubled = apps
    .map((app) => ({ kind: "app" as const, key: app.key, app, ...statusOf(app) }))
    .filter(({ trouble, lead }) => trouble && (trouble !== "failed" || now - +lastTransition(lead) < FAILED_FOR))
    .sort((a, b) => {
      const [x, y] = [changedAt(a), changedAt(b)];
      return x === y ? a.key.localeCompare(b.key) : y > x ? 1 : -1;
    });

  const disks = hosts
    .filter((host) => host.available)
    .flatMap((host) => {
      const drives = hostDrives(host);
      return drives
        .filter(({ percent }) => percent > DISK_FULL)
        .map(({ name, percent }) => ({
          kind: "disk" as const,
          key: `disk/${host.id}/${name}`,
          host,
          drive: drives.length > 1 ? name : undefined,
          percent,
        }));
    });

  return [...troubled, ...disks];
}
