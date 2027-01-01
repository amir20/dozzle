<template>
  <div class="text-primary flex flex-1 items-center gap-3 p-2 font-sans text-xs" data-last-visit>
    <div class="bg-primary/35 h-px flex-1"></div>
    <time :datetime="logEntry.since.toISOString()">{{ $t("last-visit.marker", { time }) }}</time>
    <div class="bg-primary/35 h-px flex-1"></div>
  </div>
</template>

<script lang="ts" setup>
import { LastVisitLogEntry } from "@/models/LogEntry";

const { logEntry } = defineProps<{
  logEntry: LastVisitLogEntry;
}>();

const time = useVisitTime(() => logEntry.since);
</script>
