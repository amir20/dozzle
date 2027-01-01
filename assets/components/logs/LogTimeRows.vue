<template>
  <template v-if="nested">
    <!-- Not folded away: where the volume strip does not fit, this is the only way to a time. -->
    <GoToTimeRow />
    <li>
      <details>
        <summary>
          <mdi:clock-outline />
          {{ $t("time-range.title") }}
          <span class="value">{{ anchor ? clock.format(anchor) : label }}</span>
        </summary>
        <ul class="menu">
          <LogTimeRows :container :range :anchor />
        </ul>
      </details>
    </li>
  </template>
  <template v-else>
    <template v-for="row in rows" :key="row.key">
      <li>
        <button type="button" @click="row.run()">
          <mdi:check class="w-4" v-if="row.active" />
          <div v-else class="w-4"></div>
          {{ row.label }}
        </button>
      </li>
      <GoToTimeRow v-if="row.key === 'live' && !isMobile" />
    </template>
    <li>
      <button type="button" @click="custom()">
        <mdi:calendar-range class="w-4" />
        {{ $t("time-range.custom") }}…
      </button>
    </li>
  </template>
</template>

<script lang="ts" setup>
import type { Container } from "@/models/Container";
import type { TimeRange } from "@/composable/logs/timeRange";
import { useMetricsClock, windowClock } from "@/composable/cloud/metricsTime";

// The time range rows, shared by the filter chip and the phone's actions menu, where
// `nested` folds them under one row. Renders bare `li`s, like LogFilterRows.
const { container, range, anchor, nested } = defineProps<{
  container: Container;
  range: TimeRange;
  /** The moment a frozen view was opened on, when it is not a range. */
  anchor?: Date;
  nested?: boolean;
}>();

const { rows, label, custom } = useTimeRangeMenu(
  () => container,
  () => range,
  () => anchor,
);
const clock = useMetricsClock(windowClock("7d"));
</script>
