<template>
  <!-- Severity rides on the icon; the panel stays neutral. -->
  <div class="flex items-start gap-3 p-4" data-error>
    <span
      class="shrink-0 rounded-full p-1.5"
      :class="cloudStatusError === 'auth' ? 'bg-error/10 text-error' : 'bg-warning/10 text-warning'"
    >
      <mdi:alert-circle-outline v-if="cloudStatusError === 'auth'" class="size-5" />
      <mdi:cloud-off-outline v-else class="size-5" />
    </span>
    <div class="min-w-0 flex-1">
      <p class="text-sm">
        {{ cloudStatusError === "auth" ? $t("cloud.error") : $t("cloud.error-unavailable") }}
      </p>
      <button
        v-if="cloudStatusError === 'auth' && canLink"
        type="button"
        class="btn btn-primary btn-sm mt-3"
        @click="tryCloudLink('cloud')"
      >
        <mdi:link-variant class="text-base" />
        {{ $t("cloud.relink-instance") }}
      </button>
      <button v-else type="button" class="btn btn-sm mt-3" @click="fetchCloudStatus">
        <mdi:refresh class="text-base" />
        {{ $t("button.retry") }}
      </button>
    </div>
  </div>
</template>

<script lang="ts" setup>
const { canLink } = useCloudSurface();
const { cloudStatusError, fetchCloudStatus } = useCloudConfig();
</script>
