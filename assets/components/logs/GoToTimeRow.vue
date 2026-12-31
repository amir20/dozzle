<template>
  <!-- A moment is part of an app's address, so only its page can go to one. -->
  <li v-if="app && isMainView">
    <a @click="open = true" data-testid="go-to-time">
      <mdi:clock-start class="w-4" />
      {{ $t("time-range.go-to") }}…
    </a>
  </li>
</template>

<script lang="ts" setup>
const app = useRouteApp();
const isMainView = isViewContextOwner();
const open = useGoToTime();
</script>
