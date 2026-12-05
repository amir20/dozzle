<template>
  <div class="inline-flex size-4" :health="health" v-if="health" :title="health">
    <mdi:check-circle-outline v-if="health == 'healthy'" />
    <mdi:close-circle-outline v-else-if="health == 'unhealthy'" />
    <mdi:circle-outline v-else />
  </div>
</template>

<script lang="ts" setup>
import { ContainerHealth } from "@/types/Container";

defineProps<{
  health: ContainerHealth | undefined;
}>();
</script>

<style scoped>
@reference "@/main.css";
[health="unhealthy"] {
  @apply text-red;
}

[health="healthy"] {
  @apply text-green;
}
</style>
