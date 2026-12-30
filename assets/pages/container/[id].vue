<template>
  <Search />
  <!-- One copy of several, or a stopped one: anything else is on its way to the app's page. -->
  <template v-if="forwarding" />
  <ContainerLog
    :id
    show-title
    :scrollable="pinnedLogs.length > 0"
    :time-range="timeRange"
    v-else-if="currentContainer"
  />
  <RemovedContainerLog
    v-else-if="removedMode"
    :key="id"
    :id
    :removed
    :cloud="removedMode === 'cloud'"
    :scrollable="pinnedLogs.length > 0"
    @loaded="onLoaded"
  />
  <NotFound v-else-if="ready" :title="$t('error.container-not-found')" :hint="$t('error.container-not-found-hint')">
    <template #icon><octicon:container-24 class="size-5" /></template>
    <!-- Linking now can't bring this one back, so the offer is for the next removal. -->
    <template #actions v-if="!cloudAvailable && config.enableCloud && config.canLinkCloud">
      <RouterLink to="/settings/cloud" class="link link-hover text-base-content/60 flex items-center gap-1 text-xs">
        <mdi:cloud-outline class="text-info size-3.5" />
        {{ cloudConfig?.linked ? $t("error.removed-logs-stream") : $t("error.removed-logs-connect") }}
      </RouterLink>
    </template>
  </NotFound>
</template>

<script lang="ts" setup>
import { useRemovedContainer } from "@/composable/containers/removedContainer";
import { parseSince } from "@/composable/logs/timeRange";
import { useCloudSearchHandoff } from "@/composable/cloud/cloudLogSearch";
import { useCloudConfig } from "@/composable/cloud/cloudConfig";
import config from "@/stores/config";
const route = useRoute("/container/[id]");
const id = toRef(() => route.params.id);
// A relative start ("last 15m") resolves when the query changes, not on every
// render, so the stream's URL stays put while the view is open.
const timeRange = computed(() => parseSince(route.query.since));
const containerStore = useContainerStore();
const currentContainer = containerStore.currentContainer(id);
const { ready } = storeToRefs(containerStore);
// Only the columns on screen: one hidden because this view already streams it leaves the pane full width.
const pinnedLogs = useVisiblePinnedLogs();

const { removed, removedMode, onLoaded } = useRemovedContainer(id);
const { forwarding } = useAppForwarding(id, removedMode);
const { available: cloudAvailable } = useCloudSearchHandoff();
const { cloudConfig } = useCloudConfig();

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
