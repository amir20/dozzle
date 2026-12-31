<template>
  <!-- Time runs left to right in every language, as on the other charts. -->
  <svg
    dir="ltr"
    viewBox="0 0 100 24"
    preserveAspectRatio="none"
    class="text-secondary h-5 w-full overflow-visible"
    role="img"
    :aria-label="summary"
  >
    <title>{{ summary }}</title>
    <!-- Something to hover: the line itself is a pixel and a half. -->
    <rect width="100" height="24" fill="transparent" />
    <path :d="path" fill="none" stroke="currentColor" stroke-width="1.5" vector-effect="non-scaling-stroke" />
    <line
      v-for="at in plain ? [] : day.updates"
      :key="at"
      :x1="at * 100"
      :x2="at * 100"
      y1="-5"
      y2="29"
      class="stroke-base-content"
      stroke-width="1.5"
      stroke-dasharray="3 3"
      vector-effect="non-scaling-stroke"
      data-testid="updated"
    />
  </svg>
</template>

<script lang="ts" setup>
import type { MemoryDay } from "@/composable/containers/memoryDay";

// `plain` leaves out the marks for updates.
const { day, plain = false } = defineProps<{ day: MemoryDay; plain?: boolean }>();
const { t } = useI18n();

const range = computed(() => {
  const recorded = day.usage.filter((bytes) => bytes !== null);
  return { min: Math.min(...recorded), max: Math.max(...recorded) };
});

const path = computed(() => {
  const { min, max } = range.value;
  // Never less than a third of the peak from top to bottom, so a steady app draws a flat line, not its noise.
  const height = Math.max(max - min, max / 3, 1);
  const middle = (min + max) / 2;
  const y = (bytes: number) => 12 - ((bytes - middle) / height) * 20;
  let pen = "M";
  return day.usage
    .map((bytes, i) => {
      if (bytes === null) {
        pen = "M";
        return "";
      }
      const point = `${pen}${(((i + 0.5) / day.usage.length) * 100).toFixed(2)} ${y(bytes).toFixed(2)}`;
      pen = "L";
      return point;
    })
    .join("");
});

const summary = computed(() => {
  const size = (bytes: number) => formatBytes(bytes, { decimals: 1 });
  const span = `${t("label.memory-day")}: ${size(range.value.min)} – ${size(range.value.max)}`;
  return day.updates.length ? `${span}. ${t("label.app-updated")}` : span;
});
</script>
