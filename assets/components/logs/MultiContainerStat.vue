<template>
  <DefineDetails>
    <div class="divide-base-content/10 flex flex-col divide-y">
      <StatCard
        v-for="chart in charts"
        :key="chart.id"
        class="gap-2 px-4 py-3"
        :label="chart.label"
        :title="chart.title"
      >
        <template v-if="hovered?.chart === chart.id" #aside
          ><span data-testid="stat-hover-time">{{ hoveredAgo }}</span></template
        >
        <template #value="{ hoveredValue }">
          <span class="font-mono tabular-nums">
            <span class="text-[13px] font-semibold">{{ chart.format(hoveredValue ?? chart.value) }}</span>
            <span class="text-base-content/45 text-[11px]"> / {{ chart.limit }}</span>
          </span>
        </template>
        <template #chart="{ onHoverValue, onHoverEnd }">
          <BarChart
            ref="barCharts"
            :chart-data="chart.data"
            :sampled-from="sampledFrom"
            :bar-class="chart.barClass"
            class="h-8 w-full"
            @hover-value="
              (value: number, index: number, bars: number) => (
                onHoverValue(value),
                (hovered = { chart: chart.id, index, bars })
              )
            "
            @hover-end="(onHoverEnd(), (hovered = null))"
          />
        </template>
      </StatCard>
      <IOCard
        :network-rx="networkRate.rx"
        :network-tx="networkRate.tx"
        :disk-read="diskRate.read"
        :disk-write="diskRate.write"
      />
    </div>
  </DefineDetails>
  <Details v-if="inline" v-bind="$attrs" />
  <!-- Two numbers in the bar; the charts, limits, network and disk behind them open on hover. -->
  <Popover
    v-else
    v-bind="$attrs"
    hover
    placement="bottom-end"
    :close-on-select="false"
    panel-class="rounded-box border-base-content/10 bg-base-200 w-72 border shadow-lg"
  >
    <template #trigger>
      <button
        type="button"
        class="btn btn-ghost btn-sm h-7 min-h-7 gap-3 px-2 text-xs font-normal pointer-coarse:h-11"
        data-testid="stats"
      >
        <span v-for="item in summary" :key="item.label" class="flex items-baseline gap-1.5">
          <span class="text-base-content/50 text-[10px] font-medium tracking-wider">{{ item.label }}</span>
          <!-- Room for the usual widest value, so the row does not shift every second. -->
          <span class="min-w-[5ch] font-mono tabular-nums">{{ item.value }}</span>
          <BarChart
            ref="trends"
            :chart-data="item.data"
            :sampled-from="sampledFrom"
            :bar-class="item.barClass"
            class="pointer-events-none h-4 w-12 self-center max-md:hidden"
          />
        </span>
      </button>
    </template>
    <template #default="{ open }"><Details v-if="open" /></template>
  </Popover>
</template>

<script lang="ts" setup>
import { Container, Stat, emptyStat } from "@/models/Container";
import StatCard from "@/components/ui/StatCard.vue";
import IOCard from "@/components/ui/IOCard.vue";
import BarChart from "@/components/ui/BarChart.vue";

defineOptions({ inheritAttrs: false });
const [DefineDetails, Details] = createReusableTemplate();

const { containers, inline = false } = defineProps<{
  containers: Container[];
  /** Only the charts, for a panel that is already open. */
  inline?: boolean;
}>();

const { t } = useI18n();

// shallow, for the reason given on HostCard's own totalStat.
const totalStat = shallowRef<Stat>(emptyStat());
const { history, reset } = useSimpleRefHistory(totalStat, { capacity: 300 });

// The padded head of the series, which is not data. See `Container.statsHistory`.
const sampledCount = ref(0);
const sampledFrom = computed(() => Math.max(0, history.value.length - sampledCount.value));
const { hosts } = useHosts();
const barCharts = useTemplateRef<{ recalculate: () => void }[]>("barCharts");
const trends = useTemplateRef<{ recalculate: () => void }[]>("trends");
const networkRate = ref({ rx: 0, tx: 0 });
const diskRate = ref({ read: 0, write: 0 });

const roundCPU = (num: number) => (Number.isInteger(num) ? num.toFixed(0) : num.toFixed(1));

const limits = computed(() => totalLimits(containers, hosts.value));

// sumStats leaves cpu at 100 per core; here it is a share of the cores the view can use.
const share = (stat: Stat): Stat => ({ ...stat, cpu: stat.cpu / (limits.value.cpu || 1) });

// Keyed on the ids rather than the array, which the store hands over fresh on every
// list update: reseeding then would paint a stopped container's history back in. A container
// that came with the page gets its history a moment later, which does reseed.
watch(
  () => containers.map((c) => c.id + (c.sampledStats ? "" : "*")).join(","),
  () => {
    const initial = sumHistory(containers, limits.value.memory).map(share);
    totalStat.value = initial.at(-1)!;
    reset({ initial });
    // `max`, not `min`: the two only differ when one container's history is
    // shorter than another's, which means that container did not exist yet, and
    // zero is its honest contribution to a total. Taking the min would let one
    // newly created container blank the sampled region for everything else.
    sampledCount.value = Math.min(300, Math.max(0, ...containers.map((c) => c.sampledStats)));
    // Charts cache their downsampled bars and only patch the last bar per tick;
    // a container switch replaces the whole series, so force a full recalculate.
    nextTick(() => {
      for (const chart of [...(barCharts.value ?? []), ...(trends.value ?? [])]) chart.recalculate();
    });
  },
  { immediate: true },
);

useIntervalFn(() => {
  const previousStat = totalStat.value;
  totalStat.value = share(
    sumStats(
      containers.map((container) => ({ container, stat: container.stat })),
      limits.value.memory,
    ),
  );
  sampledCount.value = Math.min(300, sampledCount.value + 1);

  networkRate.value = {
    rx: Math.max(0, totalStat.value.networkRxTotal - previousStat.networkRxTotal),
    tx: Math.max(0, totalStat.value.networkTxTotal - previousStat.networkTxTotal),
  };
  diskRate.value = {
    read: Math.max(0, totalStat.value.diskReadTotal - previousStat.diskReadTotal),
    write: Math.max(0, totalStat.value.diskWriteTotal - previousStat.diskWriteTotal),
  };
}, 1000);

// One sample a second, newest last. BarChart folds the series into equal runs of
// ceil(samples / bars), so the run's middle sample is the moment that bar stands for.
const hovered = ref<{ chart: "cpu" | "mem"; index: number; bars: number } | null>(null);
const hoveredAgo = computed(() => {
  if (!hovered.value) return "";
  const length = history.value.length;
  const size = Math.ceil(length / Math.max(1, hovered.value.bars));
  const sample = Math.min(length - 1, hovered.value.index * size + Math.floor(size / 2));
  return formatAgo((length - 1 - sample) * 1000);
});

const cpuData = computed(() =>
  history.value.map((stat) => ({
    percent: Math.max(0, stat.cpu),
    value: Math.max(0, stat.cpu),
  })),
);

const memoryData = computed(() =>
  history.value.map((stat) => ({
    percent: stat.memory,
    value: stat.memoryUsage,
  })),
);

const cpuText = (value: number) => `${Math.max(0, value).toFixed(1)}%`;
const memoryText = (value: number) => formatBytes(value, { short: true, decimals: 1 });

const summary = computed(() => [
  { label: "CPU", value: cpuText(totalStat.value.cpu), data: cpuData.value, barClass: "text-primary" },
  { label: "MEM", value: memoryText(totalStat.value.memoryUsage), data: memoryData.value, barClass: "text-secondary" },
]);

const charts = computed(() => [
  {
    id: "cpu" as const,
    label: "CPU",
    title: t("tooltip.cpu-usage", { cpu: totalStat.value.cpu.toFixed(2), cores: roundCPU(limits.value.cpu) }),
    value: totalStat.value.cpu,
    limit: roundCPU(limits.value.cpu),
    format: cpuText,
    data: cpuData.value,
    barClass: "text-primary",
  },
  {
    id: "mem" as const,
    label: "MEM",
    title: t("tooltip.memory-usage", {
      used: formatBytes(totalStat.value.memoryUsage),
      total: formatBytes(limits.value.memory),
    }),
    value: totalStat.value.memoryUsage,
    limit: memoryText(limits.value.memory),
    format: memoryText,
    data: memoryData.value,
    barClass: "text-secondary",
  },
]);
</script>
