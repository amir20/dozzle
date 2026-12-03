<template>
  <!--
    One picture under an answer. Cloud measured every number and the assistant
    only chose which picture to show, so this draws what came and never
    recomputes it. Each type is built from the component that already draws the
    same thing elsewhere in Dozzle: the metrics panel's bars, the search
    volume strip, the log viewer's level dot and timestamp.
  -->
  <div class="border-base-content/10 rounded-lg border p-3 text-xs" :data-visual="visual.type">
    <div class="mb-2 flex items-baseline gap-2">
      <span class="truncate font-mono font-semibold">{{ title }}</span>
      <span v-if="visual.hostName && visual.type !== 'host_usage'" class="text-base-content/50 truncate">{{
        visual.hostName
      }}</span>
      <span v-if="aside" class="ms-auto shrink-0 font-mono tabular-nums">{{ aside }}</span>
    </div>

    <template v-if="visual.type === 'memory_vs_limit'">
      <p v-if="facts" class="mb-2">{{ facts }}</p>
      <p v-if="visual.facts?.capped" class="text-base-content/50 mb-2">{{ $t("cloud-chat.visual.floor") }}</p>
      <div v-if="bars.length">
        <span class="text-base-content/60 font-semibold tracking-wide uppercase">{{
          $t("cloud-chat.visual.memory")
        }}</span>
        <BarChart
          :chart-data="bars"
          bar-class="text-secondary"
          :max="limit ? 100 : undefined"
          class="mt-1 h-16"
          @hover-value="onHover"
          @hover-end="hovered = null"
        />
        <div
          dir="ltr"
          v-if="range.from && range.to"
          class="text-base-content/40 mt-2 flex justify-between gap-2 font-mono tabular-nums"
          data-range
        >
          <span class="shrink-0">{{ clock.format(new Date(range.from)) }}</span>
          <span v-if="moment" class="text-base-content/70 truncate" data-moment>{{ moment }}</span>
          <span class="shrink-0">{{ clock.format(new Date(range.to)) }}</span>
        </div>
      </div>
    </template>

    <div v-else-if="visual.type === 'cpu_over_time' && visual.points?.length">
      <span class="text-base-content/60 font-semibold tracking-wide uppercase">{{ $t("label.cpu") }}</span>
      <BarChart
        :chart-data="cpuBarData"
        bar-class="text-primary"
        class="mt-1 h-16"
        @hover-value="onHover"
        @hover-end="hovered = null"
      />
      <div
        dir="ltr"
        v-if="range.from && range.to"
        class="text-base-content/40 mt-2 flex justify-between gap-2 font-mono tabular-nums"
        data-range
      >
        <span class="shrink-0">{{ clock.format(new Date(range.from)) }}</span>
        <span v-if="moment" class="text-base-content/70 truncate" data-moment>{{ moment }}</span>
        <span class="shrink-0">{{ clock.format(new Date(range.to)) }}</span>
      </div>
    </div>

    <!-- Network in and out, or a host's CPU and memory: small charts stacked
         over one shared time axis. -->
    <div v-else-if="charts.length">
      <section v-for="chart in charts" :key="chart.key" class="mb-2 last:mb-0" :data-chart="chart.key">
        <span class="text-base-content/60 font-semibold tracking-wide uppercase">{{ chart.label }}</span>
        <BarChart
          :chart-data="chart.data"
          :bar-class="chart.colorClass"
          class="mt-1 h-12"
          @hover-value="(value, index, bars, peak) => onHover(value, index, bars, peak, chart.format)"
          @hover-end="hovered = null"
        />
      </section>
      <div
        dir="ltr"
        v-if="range.from && range.to"
        class="text-base-content/40 mt-2 flex justify-between gap-2 font-mono tabular-nums"
        data-range
      >
        <span class="shrink-0">{{ clock.format(new Date(range.from)) }}</span>
        <span v-if="moment" class="text-base-content/70 truncate" data-moment>{{ moment }}</span>
        <span class="shrink-0">{{ clock.format(new Date(range.to)) }}</span>
      </div>
    </div>

    <SearchVolume
      v-else-if="visual.type === 'pattern_count' && visual.volume?.length"
      :buckets="visual.volume"
      :step-ns="visual.stepNs ?? 0"
      :end="visual.to"
    />

    <ul v-else-if="visual.type === 'container_ranking'" class="space-y-1.5">
      <li v-for="row in visual.rows ?? []" :key="`${row.hostId}/${row.container}`">
        <div class="flex items-baseline gap-2">
          <span class="truncate font-mono">{{ row.container }}</span>
          <span v-if="row.hostName" class="text-base-content/50 truncate">{{ row.hostName }}</span>
          <span class="ms-auto shrink-0 font-mono tabular-nums">{{ rankValue(row.value) }}</span>
        </div>
        <div class="bg-base-content/10 mt-0.5 h-1 rounded-full">
          <div class="bg-primary h-1 rounded-full" :style="{ width: `${(row.value / rankMax) * 100}%` }"></div>
        </div>
      </li>
    </ul>

    <ul v-else-if="visual.type === 'logs'" class="space-y-1 font-mono">
      <li v-for="(line, i) in visual.lines ?? []" :key="i" class="flex items-start gap-2">
        <LogLevel :level="line.level as Level" />
        <LogDate v-if="line.timestamp" :date="new Date(line.timestamp)" />
        <span class="min-w-0 truncate" :title="line.message">{{ line.message }}</span>
      </li>
    </ul>

    <template v-else-if="visual.type === 'container_events'">
      <p>{{ eventsLine }}</p>
      <p v-if="visual.facts?.capped" class="text-base-content/50 mt-2">{{ $t("cloud-chat.visual.floor") }}</p>
    </template>
  </div>
</template>

<script lang="ts" setup>
import type { Level } from "@/models/LogEntry";
import {
  cpuBars,
  cpuPeak,
  factsLine,
  memoryBars,
  type ChatVisual,
  type ChatVisualPoint,
} from "@/composable/cloud/chatVisuals";
import { hoverSpan, spanMiddle, useMetricsClock, windowClock } from "@/composable/cloud/metricsTime";

const { visual } = defineProps<{ visual: ChatVisual }>();
const { t } = useI18n();

const title = computed(() => {
  if (visual.type === "container_ranking") return t(`cloud-chat.visual.top-${visual.metric ?? "cpu"}`);
  if (visual.type === "pattern_count") return `${visual.container} · "${visual.query}"`;
  if (visual.type === "host_usage") return visual.hostName || visual.hostId || "";
  return visual.container ?? "";
});

const facts = computed(() => (visual.facts ? factsLine(visual.facts) : ""));
// "Nothing recorded" is only true where cloud stores events for the container
// at all; without an event alert there is nothing to count, which is a
// different sentence.
const eventsLine = computed(() => {
  if (facts.value) return facts.value;
  if (visual.facts && !visual.facts.eventsRecorded) return t("cloud-chat.visual.no-events-stored");
  return t("cloud-chat.visual.no-events");
});
const limit = computed(() => visual.memoryLimit ?? 0);
const bars = computed(() => memoryBars(visual.points ?? [], limit.value));
const cpuBarData = computed(() => cpuBars(visual.points ?? []));

const pct = (v: number) => `${v.toFixed(1)}%`;
const bytes = (v: number) => formatBytes(v, { decimals: 1 });
const rateBars = (rate: (p: ChatVisualPoint) => number | undefined) =>
  (visual.points ?? []).map((p) => ({ percent: rate(p) ?? 0, value: rate(p) ?? 0 }));
// Out first, like the metrics panel's readout.
const charts = computed(() => {
  const points = visual.points ?? [];
  if (!points.length) return [];
  if (visual.type === "network_over_time")
    return [
      {
        key: "tx",
        label: `${t("label.network")} ↑`,
        colorClass: "text-info",
        data: rateBars((p) => p.networkTx),
        format: formatRate,
      },
      {
        key: "rx",
        label: `${t("label.network")} ↓`,
        colorClass: "text-info",
        data: rateBars((p) => p.networkRx),
        format: formatRate,
      },
    ];
  if (visual.type === "host_usage")
    return [
      { key: "cpu", label: t("label.cpu"), colorClass: "text-primary", data: cpuBars(points), format: pct },
      {
        key: "memory",
        label: t("cloud-chat.visual.memory"),
        colorClass: "text-secondary",
        data: memoryBars(points, 0),
        format: bytes,
      },
    ];
  return [];
});

// The one number the picture is about, at the end of its title line.
const aside = computed(() => {
  if (visual.type === "pattern_count" && visual.total != null)
    return t("cloud-chat.visual.matches", { n: visual.total.toLocaleString() });
  if (visual.type === "memory_vs_limit" && visual.facts?.memoryPeak) {
    const peak = formatBytes(visual.facts.memoryPeak, { decimals: 1 });
    return limit.value
      ? t("cloud-chat.visual.peak-of-limit", { peak, limit: formatBytes(limit.value, { decimals: 1 }) })
      : t("cloud-chat.visual.peak", { peak });
  }
  if (visual.type === "cpu_over_time") {
    const peak = cpuPeak(visual.points ?? []);
    if (peak !== undefined) return t("cloud-chat.visual.peak", { peak: `${peak.toFixed(1)}%` });
  }
  return "";
});

const rankMax = computed(() => Math.max(1e-9, ...(visual.rows ?? []).map((r) => r.value)));
function rankValue(value: number) {
  if (visual.metric === "memory") return formatBytes(value, { decimals: 1 });
  if (visual.metric === "cpu") return `${value.toFixed(1)}%`;
  return value.toLocaleString();
}

// The bars on their own are a shape with no time on it. The window's ends sit
// under the chart, and the hovered bar's moment and value between them, the
// same row the metrics rail draws.
type Hover = { index: number; bars: number; value: number; peak?: number; format?: (v: number) => string };
const hovered = ref<Hover | null>(null);
function onHover(value: number, index: number, bars: number, peak?: number, format?: (v: number) => string) {
  hovered.value = { index, bars, value, peak, format };
}

// Past a few hours the clock alone is ambiguous, so the date comes along.
const clock = useMetricsClock(() => windowClock(range.value.to - range.value.from > 6 * 3600_000 ? "24h" : "1h"));
const range = computed(() => {
  const points = visual.points ?? [];
  return { from: visual.from || points[0]?.ts || 0, to: visual.to || points.at(-1)?.ts || 0 };
});

const formatPoint = (v: number) =>
  visual.type === "cpu_over_time" ? `${v.toFixed(1)}%` : formatBytes(v, { decimals: 1 });

const moment = computed(() => {
  const hover = hovered.value;
  const points = visual.points ?? [];
  if (!hover || !points.length) return "";
  const ts = points[spanMiddle(hoverSpan(points.length, hover))]?.ts;
  if (ts === undefined) return "";
  // A stacked chart says how its own values read; the single charts go by type.
  const format = hover.format ?? formatPoint;
  const parts = [clock.value.format(new Date(ts)), format(hover.value)];
  if (hover.peak !== undefined && hover.peak > hover.value)
    parts.push(t("cloud-chat.visual.peak", { peak: format(hover.peak) }));
  return parts.join(" · ");
});
</script>
