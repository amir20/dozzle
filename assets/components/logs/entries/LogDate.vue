<template>
  <!-- Deliberately unboxed: in a wall of monospace text the timestamp is a
       reference, not content, so it reads as a quiet left column and only
       sharpens when the row is hovered. The <bdi> matters under rtl: an Arabic date
       carries right-to-left marks between its parts, which scramble inside the
       left-to-right log list unless the date keeps its own direction. -->
  <div
    class="text-base-content/45 group-hover/entry:text-base-content/80 pt-px whitespace-nowrap tabular-nums transition-colors"
  >
    <bdi><DateTime :date="date" /></bdi>
  </div>
</template>
<script lang="ts" setup>
defineProps<{
  date: Date;
}>();
</script>
