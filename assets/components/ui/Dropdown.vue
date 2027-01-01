<template>
  <Popover
    :placement="placement"
    panel-class="rounded-box border-base-content/20 bg-base-200 min-w-52 border p-2 shadow-sm"
    :close-on-select="false"
    @open="$emit('opened')"
    @close="$emit('closed')"
  >
    <template #trigger>
      <button type="button" :class="triggerClass" :aria-label="label">
        <slot name="trigger"></slot>
      </button>
    </template>
    <template #default="{ close }">
      <slot name="content" :close="close"></slot>
    </template>
  </Popover>
</template>

<script setup lang="ts">
const { placement = "bottom-start", triggerClass = "btn btn-circle btn-sm" } = defineProps<{
  placement?: PopoverPlacement;
  triggerClass?: string;
  /** Names a trigger that is only an icon. */
  label?: string;
}>();

defineEmits<{ opened: []; closed: [] }>();
</script>
