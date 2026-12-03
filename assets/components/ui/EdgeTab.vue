<template>
  <!--
    What a hidden column leaves behind: a slim tab stuck to the screen edge, vertically
    centered. Small enough to forget, findable when you want the column back. The nav
    and the cloud rail both use it, one per edge, so the two read as the same gesture.
  -->
  <button
    type="button"
    class="border-base-content/15 bg-base-200 hover:bg-base-300 hover:text-base-content text-base-content/60 fixed top-1/2 z-30 -translate-y-1/2 border py-3 shadow-sm transition-colors"
    :class="
      side === 'left' ? 'start-0 rounded-e-md border-s-0 ps-0.5 pe-1' : 'end-0 rounded-s-md border-e-0 ps-1 pe-0.5'
    "
    :title="label"
    :aria-label="label"
  >
    <mdi:chevron-right v-if="side === 'left'" class="size-4 rtl:-scale-x-100" />
    <mdi:chevron-left v-else class="size-4 rtl:-scale-x-100" />
  </button>
</template>

<script lang="ts" setup>
// "left" is the start edge (the sidebar side) and "right" the end edge; both mirror under rtl.
defineProps<{ side: "left" | "right"; label: string }>();
</script>
