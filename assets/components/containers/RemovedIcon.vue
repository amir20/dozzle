<template>
  <!-- A removed container: the cloud when Dozzle Cloud has its logs to open, the bin when nothing does. -->
  <mdi:cloud-outline v-if="available" :title="$t('removed-container.in-cloud')" />
  <mdi:trash-can-outline v-else />
</template>

<script lang="ts" setup>
import { useCloudSearchHandoff } from "@/composable/cloud/cloudLogSearch";

const { available } = useCloudSearchHandoff();
</script>
