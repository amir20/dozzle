<template>
  <!-- A moment is part of the address, so only a page can go to one, not a pinned column. -->
  <li v-if="page">
    <button type="button" @click="open = true" data-testid="go-to-time">
      <mdi:clock-start class="w-4" />
      {{ $t("time-range.go-to") }}…
    </button>
  </li>
</template>

<script lang="ts" setup>
import { appPageKey } from "@/composable/logs/appPage";
const page = inject(appPageKey, undefined);
const open = useGoToTime();
</script>
