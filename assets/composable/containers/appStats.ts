import { Container, emptyStat, isStopped, type Stat } from "@/models/Container";
import type { App } from "@/models/appKey";
import type { Host } from "@/stores/hosts";

/** What a total over containers is measured against. A stopped container is not using its
 *  share, so it only counts when nothing in the view is running. */
export function totalLimits(containers: Container[], hosts: Record<string, Host>) {
  const running = containers.filter((c) => !isStopped(c));
  const counted = running.length > 0 ? running : containers;
  const containersByHost = new Map<string, Container[]>();
  counted.forEach((container) => {
    if (!containersByHost.has(container.host)) {
      containersByHost.set(container.host, []);
    }
    containersByHost.get(container.host)!.push(container);
  });

  let totalCpu = 0;
  let totalMemory = 0;

  containersByHost.forEach((hostContainers, hostId) => {
    const hostInfo = hosts[hostId];
    const hostTotalMemory = hostInfo?.memTotal || 0;
    const hostTotalCpu = hostInfo?.nCPU || 0;

    const hasUnlimitedCpu = hostContainers.some((c) => !c.cpuLimit || c.cpuLimit <= 0);
    const hasUnlimitedMemory = hostContainers.some((c) => !c.memoryLimit);

    if (hasUnlimitedCpu) {
      totalCpu += hostTotalCpu;
    } else {
      const sumCpu = hostContainers.reduce((sum, c) => sum + (c.cpuLimit || 0), 0);
      totalCpu += Math.min(sumCpu, hostTotalCpu);
    }

    if (hasUnlimitedMemory) {
      totalMemory += hostTotalMemory;
    } else {
      const sumMemory = hostContainers.reduce((sum, c) => sum + (c.memoryLimit || 0), 0);
      totalMemory += Math.min(sumMemory, hostTotalMemory);
    }
  });

  return { cpu: totalCpu, memory: totalMemory };
}

/**
 * Docker reports cpu as 100 per core, so the raw figures add up and the sum is then
 * taken against the cores the view can use. Adding each container's own percentage
 * instead mixed denominators: two half-core containers at full load read 200% of one.
 * A stopped container keeps its last sample, which is not what it uses now, so it adds
 * no cpu or memory. Its I/O counters stay in so the totals do not drop and fake a rate.
 */
export function sumStats(samples: { container: Container; stat: Stat }[], memoryLimit: number): Stat {
  const raw = samples.reduce((acc, { container, stat }) => {
    const running = !isStopped(container);
    return {
      cpu: acc.cpu + (running ? stat.cpu : 0),
      memory: acc.memory + (running ? stat.memory : 0),
      memoryUsage: acc.memoryUsage + (running ? stat.memoryUsage : 0),
      networkRxTotal: acc.networkRxTotal + stat.networkRxTotal,
      networkTxTotal: acc.networkTxTotal + stat.networkTxTotal,
      diskReadTotal: acc.diskReadTotal + stat.diskReadTotal,
      diskWriteTotal: acc.diskWriteTotal + stat.diskWriteTotal,
    };
  }, emptyStat());
  return { ...raw, memory: memoryLimit > 0 ? (raw.memoryUsage / memoryLimit) * 100 : raw.memory };
}

/** The last 300 samples of all the containers added up, oldest first, lined up on the newest. */
export function sumHistory(containers: Container[], memoryLimit: number): Stat[] {
  return Array.from({ length: 300 }, (_, i) =>
    sumStats(
      containers.flatMap((container) => {
        const stat = container.statsHistory.at(i - 300);
        return stat ? [{ container, stat }] : [];
      }),
      memoryLimit,
    ),
  );
}

/**
 * The stats of an app as if it were one container, so that everything that shows a
 * container's stats can show an app's. An app with one copy is that copy.
 */
export function useAppStats(apps: () => App[]) {
  const { hosts } = useHosts();
  const totals = shallowRef(new Map<string, Container>());

  const stateOf = (copies: Container[]) => (copies.some((c) => c.state === "running") ? "running" : copies[0].state);
  const combine = (id: string, copies: Container[]) => {
    const { cpu, memory } = totalLimits(copies, hosts.value);
    // `max`, not `min`, for the reason MultiContainerStat gives.
    const sampled = Math.max(...copies.map((c) => c.sampledStats));
    const { image, command, host, created, startedAt, finishedAt } = copies[0];
    return reactive(
      new Container({
        ...{ id, name: id, image, command, host, created, startedAt, finishedAt },
        state: stateOf(copies),
        cpuLimit: cpu,
        memoryLimit: memory,
        stats: sampled ? sumHistory(copies, memory).slice(-sampled) : [],
      }),
    ) as Container;
  };

  watch(
    apps,
    (list) => {
      const next = new Map<string, Container>();
      for (const { key, copies } of list) {
        if (copies.length === 1) continue;
        // Starts over when a copy's history arrives after it, as it does for one that came with the page.
        const id = copies.map((c) => c.id + (c.sampledStats ? "" : "*")).join();
        const kept = totals.value.get(key);
        const total = kept?.id === id ? kept : combine(id, copies);
        total.state = stateOf(copies);
        next.set(key, total);
      }
      totals.value = next;
    },
    { immediate: true, flush: "sync" },
  );

  useIntervalFn(() => {
    for (const { key, copies } of apps()) {
      const total = totals.value.get(key);
      if (!total) continue;
      const { cpu, memory } = totalLimits(copies, hosts.value);
      total.cpuLimit = cpu;
      total.updateStat(
        sumStats(
          copies.map((container) => ({ container, stat: container.stat })),
          memory,
        ),
      );
    }
  }, 1000);

  return (app: App) => totals.value.get(app.key) ?? app.copies[0];
}
