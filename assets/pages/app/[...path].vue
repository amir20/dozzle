<template>
  <Search />
  <!-- Keyed on the app, so its log outlives every container in it, and on the moment it opens on. -->
  <AppPage v-if="app" :key="app.key" :app="app">
    <AppLog
      :key="`${route.query.at ?? ''} ${route.query.logId ?? ''} ${repeatedJumps}`"
      :app="app"
      :time-range="timeRange"
      :scrollable="pinnedLogs.length > 0"
    />
  </AppPage>
  <NotFound v-else-if="ready" :title="$t('error.container-not-found')" :hint="$t('error.container-not-found-hint')">
    <template #icon><octicon:container-24 class="size-5" /></template>
  </NotFound>
</template>

<script lang="ts" setup>
import { repeatedJumps } from "@/composable/logs/logJump";
import { parseAt, parseSince } from "@/composable/logs/timeRange";

const route = useRoute("/app/[...path]");
const { ready } = storeToRefs(useContainerStore());
const pinnedLogs = useVisiblePinnedLogs();
const app = useRouteApp();

// Resolved when the query changes, not on every render, so the stream's url stays put.
const timeRange = computed(() => parseAt(route.query.at) ?? parseSince(route.query.since));

watchEffect(() => {
  if (!ready.value) return;
  setTitle(app.value ? (app.value.copies.length === 1 ? app.value.copies[0].name : app.value.name) : "Not Found");
});
</script>
<route lang="yaml">
meta:
  menu: host
</route>
