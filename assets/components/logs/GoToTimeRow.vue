<template>
  <!-- A moment is part of the address, so only a page can go to one, not a pinned column. -->
  <!-- Side by side on a phone, where a row each makes the menu taller than the screen. -->
  <li v-if="page && isMobile">
    <div class="flex cursor-default items-stretch gap-1.5 p-1 hover:bg-transparent active:bg-transparent!">
      <button
        v-for="tile in tiles"
        :key="tile.key"
        type="button"
        class="bg-base-content/5 rounded-field flex min-h-16 min-w-0 flex-1 flex-col items-center justify-center gap-0.5 px-1 py-2 text-xs whitespace-normal"
        :data-testid="tile.key"
        @click="tile.run()"
      >
        <component :is="tile.icon" class="size-4 opacity-70" />
        <span class="text-center leading-tight">{{ tile.label }}</span>
        <span v-if="tile.at" class="value flex items-center gap-1">
          <mdi:cloud-outline v-if="tile.stored" class="text-info size-3" :title="$t('cloud.title')" />
          {{ stamp(tile.at) }}
        </span>
      </button>
    </div>
  </li>
  <template v-else-if="page">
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
import { allStarts, latestStart, readingFrom, startBefore } from "@/composable/logs/appStarts";
import { momentOf, parseAt } from "@/composable/logs/timeRange";
import { useMetricsClock, windowClock } from "@/composable/cloud/metricsTime";
import Latest from "~icons/mdi/rocket-launch-outline";
import Time from "~icons/mdi/clock-start";
import Start from "~icons/mdi/skip-previous-outline";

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
  const created = readable.map((d) => d.at);
  // Nothing was replaced by the oldest one. With copies left out it may be one of those.
  if (!page.hiddenIds.value.size) created.push(page.oldest.value);
  const reading = readingFrom(paused.value, visible.value, opened, page.landed.value);
  const before = startBefore(allStarts(created, latest), reading);
  // On a start already, so the one before it is next.
  const onStart = reading !== undefined && (reading === latest || created.includes(reading));
  const rows = [];
  // The same place otherwise, while the newest container is the one being read.
  if (latest !== undefined && before !== latest && reading !== latest)
    rows.push({ key: "latest-start", label: t("time-range.latest-start"), icon: Latest, at: latest, stored: false });
  if (before !== undefined)
    rows.push({
      key: "container-start",
      label: t(onStart ? "time-range.previous-start" : "time-range.container-start"),
      icon: Start,
      at: before,
      stored: before < page.oldest.value,
    });
  return rows;
});

const tiles = computed(() => [
  ...starts.value.map((row) => ({ ...row, run: () => goTo(new Date(row.at)) })),
  {
    key: "go-to-time",
    label: `${t("time-range.go-to")}…`,
    icon: Time,
    at: undefined,
    stored: false,
    run: () => (open.value = true),
  },
]);

const clock = useMetricsClock(windowClock("1h"));
const clockWithDay = useMetricsClock(windowClock("7d"));
const stamp = (at: number) =>
  (new Date(at).toDateString() === new Date().toDateString() ? clock : clockWithDay).value.format(at);
</script>
