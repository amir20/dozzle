<template>
  <WelcomeModal v-if="mounted" />
  <SetupWizard />
</template>

<script lang="ts" setup>
// Both open by themselves, seldom, and are loaded after the page. Together, because coming back
// from linking Cloud the setup claims the return before the welcome looks for it.
const { mounted } = useCloudSurface();
</script>
