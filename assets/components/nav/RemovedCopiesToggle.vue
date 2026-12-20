<template>
  <!-- A disclosure, like a group's header: trash and count say what is folded, the
       chevron that it opens. prevent/stop: the row around it is a link. -->
  <button
    type="button"
    class="text-base-content/50 hover:text-base-content hover:bg-base-content/10 flex items-center gap-0.5 rounded px-1 text-xs tabular-nums"
    data-testid="removed-copies"
    :title="$t('removed-container.more', { count })"
    :aria-label="$t('removed-container.more', { count })"
    :aria-expanded="expanded"
    @click.stop.prevent="$emit('toggle')"
  >
    <mdi:trash-can-outline class="size-3" />
    {{ count }}
    <mdi:chevron-right
      class="size-3.5 transition-transform duration-150 rtl:-scale-x-100"
      :class="{ 'rotate-90 rtl:-rotate-90': expanded }"
    />
  </button>
</template>

<script lang="ts" setup>
defineProps<{ count: number; expanded: boolean }>();
defineEmits<{ toggle: [] }>();
</script>
