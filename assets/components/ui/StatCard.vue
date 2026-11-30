<template>
  <div class="flex min-w-0 flex-col justify-center gap-1 px-3 py-1.5" :title="title">
    <div class="flex items-baseline gap-1.5 leading-none">
      <!-- A phone has no room for a spelled-out label beside the number, so the
           glyph stands in for it there; the word stays wherever it fits. -->
      <span v-if="$slots.icon" class="text-base-content/40 flex shrink-0 self-center md:hidden" :aria-label="label">
        <slot name="icon" />
      </span>
      <span
        class="text-base-content/40 shrink-0 text-[10px] font-medium tracking-wider uppercase"
        :class="{ 'max-md:hidden': $slots.icon }"
        >{{ label }}</span
      >
      <slot name="value" :hoveredValue="hoveredValue" />
      <!-- The card's own corner, for whatever qualifies the hovered value (its time). -->
      <span v-if="$slots.aside" class="text-base-content/50 ms-auto shrink-0 ps-2 font-mono text-[10px]">
        <slot name="aside" />
      </span>
    </div>
    <slot name="chart" :onHoverValue="(v: number) => (hoveredValue = v)" :onHoverEnd="() => (hoveredValue = null)" />
  </div>
</template>

<script lang="ts" setup>
defineProps<{
  label: string;
  title?: string;
}>();

const hoveredValue = ref<number | null>(null);
</script>
