<template>
  <Search />
  <!-- Keyed on what it shows, so its log outlives every container in it, and on the moment it opens on. -->
  <AppPage v-if="app && ready" :key="app.key" :app>
    <AppLog
      :key="`${route.query.at ?? ''} ${route.query.logId ?? ''} ${repeatedJumps}`"
      :app
      :time-range="timeRange"
      :scrollable="pinnedLogs.length > 0"
    />
  </AppPage>
  <NotFound
    v-else-if="ready"
    :title="missing?.title ?? $t('error.nothing-running')"
    :hint="missing ? missing.hint : $t('error.nothing-running-hint')"
  >
    <template #icon><octicon:container-24 class="size-5" /></template>
  </NotFound>
</template>

<script lang="ts" setup>
import type { App } from "@/models/appKey";
import { repeatedJumps } from "@/composable/logs/logJump";
import { parseAt, parseSince } from "@/composable/logs/timeRange";

// The log of an app, or of a group of them: every page that shows more than one container.
const { app, title } = defineProps<{
  app?: App;
  /** For the tab, when it is not the name. */
  title?: string;
  /** What to say when there is no such thing. */
  missing?: { title: string; hint?: string };
}>();

const route = useRoute();
const { ready } = storeToRefs(useContainerStore());
// Only the columns on screen: one hidden because this view already streams it leaves the pane full width.
const pinnedLogs = useVisiblePinnedLogs();

// Resolved when the query changes, not on every render, so the stream's url stays put.
const timeRange = computed(() => parseAt(route.query.at) ?? parseSince(route.query.since));

watchEffect(() => {
  if (ready.value) setTitle(app ? (title ?? app.name) : "Not Found");
});
</script>
