<template>
  <!-- A moment is part of the address, so only a page can go to one, not a pinned column. -->
  <template v-if="page">
    <li v-for="row in starts" :key="row.key">
      <button type="button" @click="goTo(new Date(row.at))" :data-testid="row.key">
        <component :is="row.icon" class="w-4" />
        {{ row.label }}
        <span class="value flex items-center gap-1">
          <mdi:cloud-outline v-if="row.stored" class="text-info size-3" :title="$t('cloud.title')" />
          {{ stamp(row.at) }}
        </span>
      </button>
    </li>
    <li>
      <button type="button" @click="open = true" data-testid="go-to-time">
        <mdi:clock-start class="w-4" />
        {{ $t("time-range.go-to") }}…
      </button>
    </li>
  </template>
</template>

<script lang="ts" setup>
import { appPageKey } from "@/composable/logs/appPage";
import { latestStart, previousStart, readingFrom } from "@/composable/logs/appStarts";
import { momentOf, parseAt } from "@/composable/logs/timeRange";
import { useMetricsClock, windowClock } from "@/composable/cloud/metricsTime";
import Latest from "~icons/mdi/rocket-launch-outline";
import Previous from "~icons/mdi/skip-previous-outline";

const page = inject(appPageKey, undefined);
const open = useGoToTime();
const goTo = useGoToMoment();
const route = useRoute();
const { containers } = useLoggingContext();
const { paused, visible } = useScrollContext();
const { t } = useI18n();

const starts = computed(() => {
  if (!page) return [];
  const shown = containers.value.filter((c) => !page.hiddenIds.value.has(c.id));
  const latest = latestStart(shown);
  const opened = momentOf(parseAt(route.query.at) ?? { kind: "live" })?.getTime();
  // Docker has no lines from before the oldest container still here. Dozzle Cloud can, as far back as it counted.
  const stored = page.starts.value && page.volume.value?.start.getTime();
  const readable = page.deploys.value.filter(
    (d) => !d.hidden && d.at >= Math.min(page.oldest.value, stored ?? Infinity),
  );
  const previous = previousStart(readable, latest, readingFrom(paused.value, visible.value, opened));
  return [
    { key: "latest-start", label: t("time-range.latest-start"), icon: Latest, at: latest, stored: false },
    {
      key: "previous-start",
      label: t("time-range.previous-start"),
      icon: Previous,
      at: previous,
      stored: !!previous && previous < page.oldest.value,
    },
  ].filter((row): row is typeof row & { at: number } => row.at !== undefined);
});

const clock = useMetricsClock(windowClock("1h"));
const clockWithDay = useMetricsClock(windowClock("7d"));
const stamp = (at: number) =>
  (new Date(at).toDateString() === new Date().toDateString() ? clock : clockWithDay).value.format(at);
</script>
