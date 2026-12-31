<template>
  <div class="flex flex-1 items-center gap-3 p-2 font-sans" data-replaced>
    <div class="bg-base-content/20 h-px flex-1"></div>
    <div class="text-base-content/70 flex flex-wrap items-center justify-center gap-1.5 text-xs">
      <span class="font-semibold">{{ $t("update-marker.replaced") }}</span>
      <span v-if="logEntry.from !== logEntry.to" class="font-mono wrap-anywhere">
        {{ logEntry.from }} &rarr; {{ logEntry.to }}
      </span>
      <template v-if="exit">
        <span class="text-base-content/40">·</span>
        <span class="font-mono" :class="{ 'text-error': exit.oomKilled }" data-exit>
          {{ exit.oomKilled ? $t("removed-container.oom") : $t("removed-container.exit", { code: exit.exitCode }) }}
        </span>
      </template>
      <span class="text-base-content/40">·</span>
      <time class="font-mono" :datetime="logEntry.date.toISOString()">{{ time }}</time>
    </div>
    <div class="bg-base-content/20 h-px flex-1"></div>
  </div>
</template>
<script lang="ts" setup>
import type { ContainerInspect } from "@/types/Container";
import { ReplacedLogEntry } from "@/models/LogEntry";

const { logEntry } = defineProps<{
  logEntry: ReplacedLogEntry;
}>();

const time = computed(() => logEntry.date.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "medium" }));

// How the old container ended: from its removal, or asked of the engine while it still has it.
const inspected = ref<Pick<ContainerInspect, "exitCode" | "oomKilled">>();
const exit = computed(() => {
  const { removed } = logEntry.before;
  if (!removed) return inspected.value;
  return removed.oomKilled || removed.exitCode !== undefined ? removed : undefined;
});
watch(
  () => (logEntry.before.end && !logEntry.before.removed ? logEntry.before.id : undefined),
  async (id) => {
    inspected.value = undefined;
    if (!id) return;
    try {
      const response = await fetch(withBase(`/api/hosts/${logEntry.before.host}/containers/${id}/inspect`));
      if (response.ok && id === logEntry.before.id) inspected.value = await response.json();
    } catch (e) {
      console.warn("Could not read how the replaced container ended", e);
    }
  },
  { immediate: true },
);
</script>
