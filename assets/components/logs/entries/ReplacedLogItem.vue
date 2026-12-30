<template>
  <div class="flex flex-1 items-center gap-3 p-2 font-sans" data-replaced>
    <div class="bg-base-content/20 h-px flex-1"></div>
    <div class="text-base-content/70 flex flex-wrap items-center justify-center gap-1.5 text-xs">
      <span class="font-semibold">{{ $t("update-marker.replaced") }}</span>
      <span v-if="logEntry.from !== logEntry.to" class="font-mono wrap-anywhere">
        {{ logEntry.from }} &rarr; {{ logEntry.to }}
      </span>
      <span class="text-base-content/40">·</span>
      <time class="font-mono" :datetime="logEntry.date.toISOString()">{{ time }}</time>
    </div>
    <div class="bg-base-content/20 h-px flex-1"></div>
  </div>
</template>
<script lang="ts" setup>
import { ReplacedLogEntry } from "@/models/LogEntry";

const { logEntry } = defineProps<{
  logEntry: ReplacedLogEntry;
}>();

const time = computed(() => logEntry.date.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "medium" }));
</script>
