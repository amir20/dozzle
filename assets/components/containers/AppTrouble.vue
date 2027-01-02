<template>
  <!-- What is wrong, in the header of an app with one copy and of one with several. -->
  <span
    v-if="status.trouble"
    class="text-base-content/80 flex min-w-0 items-center gap-1 font-sans font-medium"
    data-testid="trouble"
  >
    <mdi:alert-circle-outline
      class="size-3.5 shrink-0"
      :class="status.trouble === 'restarting' ? 'text-orange' : 'text-red'"
    />
    <span class="truncate">{{ troubleText($t, status, { copies }) }}</span>
  </span>
</template>

<script lang="ts" setup>
import type { Container } from "@/models/Container";
import { type AppStatus, troubleText } from "@/models/appStatus";

defineProps<{ status: AppStatus; copies: Container[] }>();
</script>
