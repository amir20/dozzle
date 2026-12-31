<template>
  <!-- A range with an end. A single moment opens on its app's page instead, except in the
       logs Cloud kept of a removed container.
       Keyed on the timestamp: vue-router reuses this component when only the
       datetime param changes, so without it a jump from one moment to another
       kept the first window on screen. The key throws away every piece of
       per-window state at once (loaded range, alert dedupe, the scroll to
       ?logId) instead of trying to reset each one. -->
  <template v-if="forwarding" />
  <HistoricalContainerLog
    :id
    :date
    :until
    show-title
    :scrollable="pinnedLogs.length > 0"
    v-else-if="currentContainer && until"
    :key="route.params.datetime"
  />
  <RemovedContainerLog
    v-else-if="removedMode"
    :key="`${id}-${route.params.datetime}`"
    :id
    :date
    :removed
    :cloud="removedMode === 'cloud'"
    :scrollable="pinnedLogs.length > 0"
    @loaded="onLoaded"
  />
  <NotFound v-else-if="ready" :title="$t('error.container-not-found')" :hint="$t('error.container-not-found-hint')">
    <template #icon><octicon:container-24 class="size-5" /></template>
  </NotFound>
</template>

<script lang="ts" setup>
import { useRemovedContainer } from "@/composable/containers/removedContainer";
import { parseRange } from "@/composable/logs/timeRange";
const route = useRoute("/container/[id].time.[datetime]");
const id = toRef(() => route.params.id);
const date = toRef(() => new Date(route.params.datetime));
// `?until=` makes the moment the start of a range. A later end keeps the same
// window (it is not part of the key), so extending the bottom loads in place.
const until = computed(() => {
  const range = parseRange(route.params.datetime, route.query.until);
  return range?.kind === "range" ? range.until : undefined;
});
const containerStore = useContainerStore();
const currentContainer = containerStore.currentContainer(id);
const { ready } = storeToRefs(containerStore);
const pinnedLogsStore = usePinnedLogsStore();
const { pinnedLogs } = storeToRefs(pinnedLogsStore);

const { removed, removedMode, onLoaded } = useRemovedContainer(id);
const { forwarding } = useAppForwarding(id, removedMode);

watchEffect(() => {
  if (ready.value) {
    if (currentContainer.value) {
      setTitle(currentContainer.value.name);
    } else if (removed.value) {
      setTitle(removed.value.name);
    } else {
      setTitle("Not Found");
    }
  }
});
</script>
<route lang="yaml">
meta:
  menu: host
</route>
