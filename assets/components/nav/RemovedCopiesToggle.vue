<template>
  <!-- A disclosure, like a group's header: the icon and count say what is folded (trash
       when every copy is removed), the chevron that it opens. prevent/stop: the row
       around it is a link. -->
  <button
    type="button"
    class="text-base-content/50 hover:text-base-content hover:bg-base-content/10 flex items-center gap-0.5 rounded px-1 text-xs tabular-nums"
    data-testid="removed-copies"
    :title="label"
    :aria-label="label"
    :aria-expanded="expanded"
    @click.stop.prevent="$emit('toggle')"
  >
    <mdi:trash-can-outline v-if="removed" class="size-3" />
    <mdi:layers-outline v-else class="size-3" />
    {{ count }}
    <mdi:chevron-right
      class="size-3.5 transition-transform duration-150 rtl:-scale-x-100"
      :class="{ 'rotate-90 rtl:-rotate-90': expanded }"
    />
  </button>
</template>

<script lang="ts" setup>
const { count, removed } = defineProps<{ count: number; removed: boolean; expanded: boolean }>();
defineEmits<{ toggle: [] }>();
const { t } = useI18n();
const label = computed(() => t(removed ? "removed-container.more" : "removed-container.older", { count }));
</script>
