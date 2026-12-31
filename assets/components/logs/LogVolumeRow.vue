<template>
  <!-- Only an app's page has the strip, and an upright phone has no room for it. -->
  <li v-if="app && isMainView && fitsVolumeStrip">
    <a @click="showLogVolume = !showLogVolume">
      <mdi:check class="w-4" v-if="showLogVolume" />
      <div v-else class="w-4"></div>
      {{ $t("time-range.volume") }}
    </a>
  </li>
</template>

<script lang="ts" setup>
import { showLogVolume } from "@/stores/settings";

const app = useRouteApp();
const isMainView = isViewContextOwner();
</script>
