<template>
  <LogItem :logEntry>
    <div class="log-message whitespace-pre-wrap" :data-event="logEntry.event" v-html="logEntry.message"></div>
    <!-- Unlinked, on the stop the container is still in: the moment someone asks why. -->
    <AskWhyCrashed v-if="askable && container" :container />
  </LogItem>
</template>
<script lang="ts" setup>
import { ContainerEventLogEntry } from "@/models/LogEntry";
import { isStopped } from "@/models/Container";

const { logEntry } = defineProps<{
  logEntry: ContainerEventLogEntry;
  showContainerName?: boolean;
}>();

const { currentContainer } = useContainerStore();
const container = currentContainer(toRef(() => logEntry.containerID));
const { linked, canLink } = useCloudSurface();
const askable = computed(
  () =>
    logEntry.event === "container-stopped" &&
    canLink.value &&
    !linked.value &&
    !!container.value &&
    isStopped(container.value) &&
    // Not an earlier stop still on screen; the event and the state are a moment apart.
    logEntry.date.getTime() > container.value.finishedAt.getTime() - 2000,
);
</script>

<style scoped>
@reference "@/main.css";
[data-event="container-stopped"] {
  @apply text-red;
}
[data-event="container-started"] {
  @apply text-green;
}
</style>
