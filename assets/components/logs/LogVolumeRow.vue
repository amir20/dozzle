<template>
  <!-- Only the page of an app or a group has the strip, and an upright phone has no room for it. -->
  <template v-if="page && fitsVolumeStrip">
    <li v-if="heading" class="section">{{ $t("toolbar.section-display") }}</li>
    <li>
      <button type="button" @click="showLogVolume = !showLogVolume">
        <mdi:check class="w-4" v-if="showLogVolume" />
        <div v-else class="w-4"></div>
        {{ $t("time-range.volume") }}
      </button>
    </li>
  </template>
</template>

<script lang="ts" setup>
import { appPageKey } from "@/composable/logs/appPage";
import { showLogVolume } from "@/stores/settings";

/** `heading` opens the Display section, in a menu with nothing else in it. */
const { heading = false } = defineProps<{ heading?: boolean }>();
const page = inject(appPageKey, undefined);
</script>
