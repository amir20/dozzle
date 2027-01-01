<template>
  <li class="group/nav-row relative">
    <component
      :is="tag"
      v-bind="{ ...bindings, ...$attrs }"
      class="nav-item group/nav-item"
      :class="{ 'is-active': active, 'is-muted': muted, 'has-actions': $slots.actions }"
    >
      <span class="flex size-5 shrink-0 items-center justify-center" v-if="$slots.icon">
        <slot name="icon" />
      </span>
      <!-- Names are mostly Latin: dir="auto" keeps a long one truncating at its own end
           under rtl, and text-right keeps a short one on the right edge with the rest. -->
      <span dir="auto" class="min-w-0 flex-1 truncate rtl:text-right">
        <slot>{{ label }}</slot>
      </span>
      <span class="flex shrink-0 items-center gap-1" v-if="$slots.trailing">
        <slot name="trailing" />
      </span>
    </component>
    <!-- A sibling of the row, not inside it: a button can't nest in the row's button or link. -->
    <span class="absolute inset-y-0 right-1 flex items-center" v-if="$slots.actions">
      <slot name="actions" />
    </span>
  </li>
</template>

<script lang="ts" setup>
import type { Component } from "vue";
import { RouterLink, type RouteLocationRaw } from "vue-router";

// Attributes land on the link/button rather than the wrapping <li>, so callers can
// hang click handlers, titles and state classes straight on the interactive row.
defineOptions({ inheritAttrs: false });

const {
  to,
  active = false,
  muted = false,
} = defineProps<{
  /** Renders a router-link when given, a plain button otherwise. */
  to?: RouteLocationRaw;
  label?: string;
  /** Only consulted for the button form; a router-link tracks the route itself. */
  active?: boolean;
  /** Dimmed and unclickable, e.g. an offline host. */
  muted?: boolean;
}>();

const tag = computed<Component | string>(() => (to ? RouterLink : "button"));
const bindings = computed(() => (to ? { to, activeClass: "is-active" } : { type: "button" }));
</script>

<style scoped>
@reference "@/main.css";

.nav-item {
  @apply text-base-content/85 hover:text-base-content hover:bg-base-content/8 relative flex h-8 w-full cursor-pointer items-center gap-2 rounded-md px-2 text-start text-[0.9375rem] transition-colors pointer-coarse:h-11;
}

/* Tinted rather than filled: a solid primary block on the selected row shouted
 * over the container icon and status dot sitting inside it. */
.nav-item.is-active {
  @apply bg-primary/15 text-primary font-medium;
}

/* A merged view has no single active row, so every container feeding the stream
 * carries the active row's tint in the accent colour instead. */
.nav-item.is-merged {
  @apply text-secondary bg-secondary/12 font-medium;
}

.nav-item.has-actions {
  /* Room for the actions only while they show, so an idle row keeps its whole label.
   * Here rather than as utilities on the element: this scoped px-2 is unlayered and
   * would win over any layered pr-* utility. */
  @apply max-md:pr-8;
}

li:hover > .nav-item.has-actions,
li:has(.nav-btn:focus-visible) > .nav-item.has-actions,
.nav-item.has-actions.keep-actions {
  @apply pr-8;
}

.nav-item.is-muted {
  @apply text-base-content/40 pointer-events-none;
}
</style>
