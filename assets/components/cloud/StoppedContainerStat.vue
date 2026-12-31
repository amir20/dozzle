<template>
  <!-- The live strip's shape, read from Cloud: the last minutes before the container
       stopped, since a stopped or removed container has no "now" to sample. Nothing until
       Cloud has enough to draw, so a container that sent no stats keeps the row it had.
       In the live strip's colours the numbers read as still running, so this one is the
       same parts gone quiet: an outline for the filled panel, grey bars, muted
       numbers, and the cloud it comes from leading it. No network or disk: a rate is about
       now, and a stopped container has none. -->
  <div
    v-if="points.length >= MIN_POINTS"
    class="border-base-content/20 divide-base-content/10 text-base-content/60 flex items-stretch divide-x rounded-lg border"
    :title="$t('removed-container.stopped')"
    data-testid="stopped-stats"
  >
    <span class="flex items-center px-2.5">
      <mdi:cloud-outline class="size-3.5 opacity-60" />
    </span>

    <StatCard label="CPU" class="@4xl:min-w-52">
      <template #icon><ph:cpu class="size-3.5" /></template>
      <template v-if="hovered?.chart === 'cpu'" #aside
        ><span data-testid="stat-hover-time">{{ hoveredAgo }}</span></template
      >
      <template #value="{ hoveredValue }">
        <span class="text-base-content/60 text-[13px] font-semibold tabular-nums">
          {{ Math.max(0, hoveredValue ?? last.cpu).toFixed(1) }}%
        </span>
      </template>
      <template #chart="{ onHoverValue, onHoverEnd }">
        <BarChart
          :chart-data="cpuData"
          bar-class="text-base-content/30"
          class="h-4 w-full max-md:hidden"
          @hover-value="
            (value: number, index: number, bars: number) => (
              onHoverValue(value),
              (hovered = { chart: 'cpu', index, bars })
            )
          "
          @hover-end="(onHoverEnd(), (hovered = null))"
        />
      </template>
    </StatCard>

    <StatCard label="MEM" class="@4xl:min-w-52">
      <template #icon><ph:memory class="size-3.5" /></template>
      <template v-if="hovered?.chart === 'mem'" #aside
        ><span data-testid="stat-hover-time">{{ hoveredAgo }}</span></template
      >
      <template #value="{ hoveredValue }">
        <span class="text-base-content/60 text-[13px] font-semibold tabular-nums">
          {{ formatBytes(hoveredValue ?? last.memoryUsage, { short: true, decimals: 1 }) }}
        </span>
      </template>
      <template #chart="{ onHoverValue, onHoverEnd }">
        <BarChart
          :chart-data="memoryData"
          bar-class="text-base-content/30"
          class="h-4 w-full max-md:hidden"
          @hover-value="
            (value: number, index: number, bars: number) => (
              onHoverValue(value),
              (hovered = { chart: 'mem', index, bars })
            )
          "
          @hover-end="(onHoverEnd(), (hovered = null))"
        />
      </template>
    </StatCard>
  </div>
</template>

<script lang="ts" setup>
import StatCard from "@/components/ui/StatCard.vue";
import BarChart from "@/components/ui/BarChart.vue";

type MetricPoint = {
  ts: number;
  cpu: number;
  memory: number;
  memoryUsage: number;
};

// Cloud keeps one sample per 30s (statsWindow in stats_streamer.go), so this is the
// shortest window that draws about as densely as the live strip.
const WINDOW_MINUTES = 30;
// Fewer than this is a dot, not a chart.
const MIN_POINTS = 2;

const { host, id } = defineProps<{ host: string; id: string }>();

const points = shallowRef<MetricPoint[]>([]);

// The server ends a stopped or removed container's window when it stopped, so this is the run-up
// to the exit and not the empty minutes since.
watch(
  () => [host, id],
  async () => {
    points.value = [];
    if (!host) return;
    try {
      const res = await fetch(
        withBase(`/api/cloud/hosts/${host}/containers/${id}/metrics?window=${WINDOW_MINUTES}m&buckets=60`),
      );
      if (res.ok) points.value = ((await res.json()) as { points?: MetricPoint[] }).points ?? [];
    } catch {
      // No strip is the answer to a failed read, as to an empty one.
    }
  },
  { immediate: true },
);

const last = computed(() => points.value.at(-1)!);

// The bar under the pointer. BarChart folds the series into equal runs of
// ceil(points / bars), so the run's middle point is the moment that bar stands for.
const hovered = ref<{ chart: "cpu" | "mem"; index: number; bars: number } | null>(null);
const hoveredAgo = computed(() => {
  if (!hovered.value) return "";
  const size = Math.ceil(points.value.length / Math.max(1, hovered.value.bars));
  const point = points.value[Math.min(points.value.length - 1, hovered.value.index * size + Math.floor(size / 2))];
  return point ? formatAgo(last.value.ts - point.ts) : "";
});
const cpuData = computed(() => points.value.map((p) => ({ percent: Math.max(0, p.cpu), value: Math.max(0, p.cpu) })));
const memoryData = computed(() => points.value.map((p) => ({ percent: p.memory, value: p.memoryUsage })));
</script>
