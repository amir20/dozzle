<template>
  <!-- Folded to one row on a phone, either way up, where the menu has to fit the screen. -->
  <li v-if="isMobile || short">
    <details>
      <summary><slot name="icon"></slot> {{ title }}</summary>
      <ul class="menu">
        <slot></slot>
      </ul>
    </details>
  </li>
  <template v-else>
    <li class="section">{{ title }}</li>
    <slot></slot>
  </template>
</template>

<script lang="ts" setup>
// A titled part of a log actions menu. Takes and renders bare `li`s inside a `ul.menu.log-menu`.
const { title } = defineProps<{ title: string }>();
const short = useMediaQuery("(max-height: 600px)");
</script>
