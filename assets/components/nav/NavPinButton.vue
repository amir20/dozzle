<template>
  <button
    type="button"
    class="icon-btn nav-btn"
    :class="
      pinned
        ? 'text-secondary'
        : 'focus-visible:opacity-100 md:opacity-0 md:group-hover/header:opacity-100 md:group-hover/nav-row:opacity-100'
    "
    :title="label"
    :aria-label="label"
    :aria-pressed="pinned"
    @click.stop.prevent="pinned = !pinned"
  >
    <ph:map-pin-simple-fill v-if="pinned" class="size-3.5" />
    <ph:map-pin-simple v-else class="size-3.5" />
  </button>
</template>

<script lang="ts" setup>
const pinned = defineModel<boolean>("pinned", { required: true });
const { t } = useI18n();
const label = computed(() => (pinned.value ? t("toolbar.unpin") : t("toolbar.pin")));
</script>
