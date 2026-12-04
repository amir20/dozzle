<template>
  <li>
    <div class="group/header flex h-7 items-center gap-1 rounded-md ps-1 pe-0.5">
      <button type="button" class="nav-group-toggle" :aria-expanded="open" @click="open = !open">
        <mdi:chevron-right
          class="size-3.5 shrink-0 transition-transform duration-150 rtl:-scale-x-100"
          :class="{ 'rotate-90 rtl:-rotate-90': open }"
        />
        <component :is="icon" v-if="icon" class="size-3.5 shrink-0" />
        <span class="truncate">{{ label }}</span>
        <span class="shrink-0 font-normal tabular-nums opacity-60" v-if="count !== undefined">{{ count }}</span>
      </button>

      <!-- Row actions stay out of the way on a pointer device and stay put on
           touch, where there is no hover to reveal them with. Collapsed rather than
           only transparent, so an idle header gives the label the whole width;
           w-0 keeps the buttons focusable, and focus opens it back up. -->
      <div
        class="flex shrink-0 items-center gap-0.5 focus-within:opacity-100 md:w-0 md:overflow-hidden md:opacity-0 md:group-hover/header:w-auto md:group-hover/header:overflow-visible md:group-hover/header:opacity-100 md:focus-within:w-auto md:focus-within:overflow-visible"
        v-if="$slots.actions"
      >
        <slot name="actions" />
      </div>
    </div>

    <ul class="border-base-content/10 ms-2.5 mt-0.5 space-y-px border-s ps-1" v-show="open">
      <slot />
    </ul>
  </li>
</template>

<script lang="ts" setup>
import type { Component } from "vue";

const { label, count, icon } = defineProps<{
  label: string;
  count?: number;
  icon?: Component;
}>();

const open = defineModel<boolean>("open", { default: true });
</script>

<style scoped>
@reference "@/main.css";

/* Deliberately quieter than an item row: the group is scaffolding, the
 * containers under it are the content. Sentence case rather than the usual
 * uppercase micro-label — a namespace like `docker-compose-project` is already
 * long, and uppercase plus letter-spacing truncated it in a 15%-wide sidebar. */
.nav-group-toggle {
  @apply text-base-content/55 hover:text-base-content/90 flex min-w-0 flex-1 cursor-pointer items-center gap-1.5 text-start text-sm font-semibold transition-colors;
}
</style>
