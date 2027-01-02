<template>
  <LogPage
    :app
    :title="app?.copies.length === 1 ? app.copies[0].name : undefined"
    :missing="{ title: $t('error.container-not-found'), hint: $t('error.container-not-found-hint') }"
  />
</template>

<script lang="ts" setup>
const app = useRouteApp();
</script>
<route lang="yaml">
meta:
  menu: host
</route>
