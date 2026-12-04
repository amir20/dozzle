<template>
  <div v-if="!isRunning" class="text-base-content/40 text-sm">&mdash;</div>
  <!-- The host card's meter cell at row size, laid out like the desktop cell: glyph,
       bar, then the number in a fixed right-aligned slot, so bars and figures line up
       from row to row instead of each value pushing its bar around. -->
  <div v-else-if="isMobile" class="flex min-w-0 items-center gap-2 px-2.5 py-2 tabular-nums">
    <component :is="type === 'cpu' ? PhCpu : PhMemory" class="text-base-content/40 size-3.5 shrink-0" />
    <div class="bg-base-content/10 h-1 min-w-0 flex-1 overflow-hidden rounded-full">
      <div
        class="h-full rounded-full transition-[width] duration-500"
        :class="
          averageValue > 90
            ? 'bg-error'
            : averageValue > 70
              ? 'bg-warning'
              : type === 'cpu'
                ? 'bg-primary'
                : 'bg-secondary'
        "
        :style="{ width: `${Math.min(Math.max(averageValue, 0), 100)}%` }"
      ></div>
    </div>
    <span class="min-w-11 text-end font-mono text-xs font-semibold">{{ mobileValue }}</span>
  </div>
  <div v-else class="flex flex-row items-center gap-2">
    <template v-if="mode === 'chart'">
      <BarChart
        class="h-4 flex-1"
        :chart-data="chartData"
        :bar-class="barClass"
        :sampled-from="sampledFrom"
        @hover-value="(value: number) => (hovered = value)"
        @hover-end="hovered = null"
      />
    </template>
    <template v-else>
      <progress class="progress flex-1" :class="progressClass" :value="averageValue" max="100"></progress>
    </template>
    <span class="min-w-12 text-end text-sm tabular-nums">{{ displayValue }}</span>
  </div>
</template>

<script setup lang="ts">
import type { Container } from "@/models/Container";
import type { Host } from "@/stores/hosts";
import PhCpu from "~icons/ph/cpu";
import PhMemory from "~icons/ph/memory";

const {
  container,
  type,
  host,
  mode = "chart",
  average = true,
} = defineProps<{
  container: Container;
  type: "cpu" | "mem";
  // a filtered user can get a container a moment before its host
  host?: Host;
  mode?: "chart" | "progress";
  // the moving average, or the latest sample as it came in
  average?: boolean;
}>();

const current = computed(() => (average ? container.movingAverage : container.stat));

const isRunning = computed(() => container.state === "running");

function totalCores(): number {
  if (container.cpuLimit && container.cpuLimit > 0) {
    return container.cpuLimit;
  }
  return host?.nCPU ?? 1;
}

// What the pointer is on, or null when it is elsewhere. The cell reads the
// hovered bar out in place of the live average, so a row's history is legible
// without leaving the table.
const hovered = ref<number | null>(null);

// `statsHistory` is padded at the front so the chart keeps its width while samples
// scroll in; the padding is not data.
const sampledFrom = computed(() => Math.max(0, container.statsHistory.length - container.sampledStats));

const chartData = computed(() => {
  if (type === "cpu") {
    const cores = totalCores();
    return container.statsHistory.map((stat) => {
      const percent = Math.min(stat.cpu / cores, 100);
      // Normalized like the number beside it: `value` is what the hover reads
      // out, and a readout in a different unit than the cell's own figure reads
      // as a bug. Unclamped, because a bar can be capped while its value is not.
      return { percent, value: stat.cpu / cores };
    });
  }
  return container.statsHistory.map((stat) => {
    const percent = Math.min(stat.memory, 100);
    return { percent, value: stat.memoryUsage };
  });
});

const averageValue = computed(() => {
  if (type === "cpu") {
    const cores = totalCores();
    return Math.min(current.value.cpu / cores, 100);
  }
  return current.value.memory;
});

const displayValue = computed(() => {
  if (type === "cpu") {
    return `${(hovered.value ?? averageValue.value).toFixed(0)}%`;
  }
  return formatBytes(hovered.value ?? current.value.memoryUsage);
});

// Short units on a phone, where the cell is a fixed width: "420M", not "419.98 MB".
const mobileValue = computed(() =>
  type === "cpu" ? displayValue.value : formatBytes(current.value.memoryUsage, { short: true, decimals: 1 }),
);

// A text colour, not a background: BarChart strokes its bars in `currentColor`.
const barClass = computed(() => {
  const value = averageValue.value;
  if (value <= 50) return "text-success";
  if (value <= 70) return "text-secondary";
  if (value <= 90) return "text-warning";
  return "text-error";
});

const progressClass = computed(() => {
  const value = averageValue.value;
  if (value <= 50) return "progress-success";
  if (value <= 70) return "progress-secondary";
  if (value <= 90) return "progress-warning";
  return "progress-error";
});
</script>
