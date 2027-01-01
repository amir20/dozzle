<template>
  <!-- Only the page of an app or a group has the strip, and an upright phone has no room for it. -->
  <li v-if="page && fitsVolumeStrip">
    <a @click="showLogVolume = !showLogVolume">
      <mdi:check class="w-4" v-if="showLogVolume" />
      <div v-else class="w-4"></div>
      {{ $t("time-range.volume") }}
    </a>
  </li>
</template>

<script lang="ts" setup>
import { appPageKey } from "@/composable/logs/appPage";
import { showLogVolume } from "@/stores/settings";

const page = inject(appPageKey, undefined);
</script>
