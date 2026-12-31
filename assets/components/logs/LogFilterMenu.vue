<template>
  <Popover hover sheet placement="bottom-end" panel-class="log-menu-panel">
    <template #trigger>
      <!-- Glyphs rather than words, so the chip stays short however much is filtered:
           the time label, and a funnel that carries a dot once a stream or level is hidden.
           The tooltip spells all of it out. -->
      <button
        type="button"
        class="btn btn-ghost btn-sm h-7 min-h-7 gap-1.5 px-2 font-normal"
        :title="summary"
        :aria-label="summary"
        data-testid="log-filters"
      >
        <template v-if="timed">
          <!-- Quiet while live, since that is the default; it only stands out once
               the view is narrowed to a slice of the log. -->
          <span
            class="flex items-center gap-1.5"
            :class="following ? 'text-base-content/70' : 'text-base-content'"
            data-testid="time-range"
          >
            <span v-if="following" class="bg-primary size-1.5 shrink-0 rounded-full"></span>
            <mdi:clock-outline v-else class="size-3.5 shrink-0 opacity-60" />
            <span class="text-xs whitespace-nowrap">{{ label }}</span>
          </span>
        </template>
        <span class="relative flex">
          <mdi:filter-outline class="size-3.5" :class="narrowed ? 'opacity-70' : 'opacity-40'" />
          <span v-if="narrowed" class="bg-primary absolute -end-0.5 -top-0.5 size-1.5 rounded-full"></span>
        </span>
      </button>
    </template>
    <ul class="menu log-menu w-full p-0">
      <template v-if="timed">
        <li class="section">{{ $t("time-range.title") }}</li>
        <LogTimeRows :container="container!" :range="range!" :anchor />
      </template>
      <GoToTimeRow v-else />
      <li class="section">{{ $t("toolbar.section-filters") }}</li>
      <LogFilterRows />
    </ul>
  </Popover>
</template>

<script lang="ts" setup>
import type { Container } from "@/models/Container";
import type { TimeRange } from "@/composable/logs/timeRange";

// A single container view passes its container and range and gets the time rows;
// a merged view has no range to pick and leaves both out.
const { container, range, anchor } = defineProps<{
  container?: Container;
  range?: TimeRange;
  /** The moment a frozen view was opened on, when it is not a range. */
  anchor?: Date;
}>();

const timed = computed(() => !!container && !!range);

// Only read while `timed`, so the assertions never see a missing container.
const { label, following } = useTimeRangeMenu(
  () => container!,
  () => range!,
  () => anchor,
);

const { streamConfig } = useLoggingContext();
const { streamSummary, levelSummary, levelsFiltered } = useLogFilterSummary();
const { t } = useI18n();
const narrowed = computed(() => levelsFiltered.value || !streamConfig.value.stdout || !streamConfig.value.stderr);

const summary = computed(() =>
  [
    timed.value ? label.value : undefined,
    `${t("toolbar.streams")}: ${streamSummary.value}`,
    `${t("toolbar.levels")}: ${levelSummary.value}`,
  ]
    .filter(Boolean)
    .join(" · "),
);
</script>
