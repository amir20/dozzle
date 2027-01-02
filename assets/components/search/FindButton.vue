<template>
  <!-- The find box of the log below, in sight: in a menu or behind a shortcut few people found it. -->
  <button
    type="button"
    class="icon-btn btn btn-ghost btn-sm w-8 shrink-0 px-0 pointer-coarse:size-11"
    :title="`${$t('toolbar.search')} (${shortcut})`"
    :aria-label="$t('toolbar.search')"
    data-testid="find-button"
    @click="showSearch = true"
  >
    <mdi:magnify class="size-4" />
  </button>
</template>

<script lang="ts" setup>
import { shortcutLabel } from "@/composable/ui/keys";

const { showSearch } = useSearchFilter();
const shortcut = shortcutLabel({ key: "f", modifiers: ["mod"] });
</script>
