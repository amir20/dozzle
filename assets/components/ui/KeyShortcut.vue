<template>
  <!-- A touch screen has no keyboard to press it on, so the hint is noise there. -->
  <span v-if="canHover" class="inline-flex shrink-0 items-center gap-0.5">
    <kbd v-for="key in keys" :key="key" class="kbd kbd-xs">{{ key }}</kbd>
  </span>
</template>

<script lang="ts" setup>
import { canHover } from "@/composable/ui/media";
import { shortcutKeys, type KeyModifier } from "@/composable/ui/keys";

// The one place a shortcut hint is drawn, so every hint names the modifier the
// way this platform does (⌘ on a Mac, Ctrl elsewhere) and in the same order.
const { char, modifiers = [] } = defineProps<{ char: string; modifiers?: KeyModifier[] }>();
const keys = computed(() => shortcutKeys({ key: char, modifiers }));
</script>
