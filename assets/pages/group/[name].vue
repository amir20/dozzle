<template>
  <LogPage :app :title="app && `${app.name} group`" />
</template>

<script lang="ts" setup>
import Containers from "~icons/octicon/container-24";

const route = useRoute("/group/[name]");
const { customGroups } = storeToRefs(useSwarmStore());

const app = useLogGroup(() => {
  const group = customGroups.value.find((g) => g.name === route.params.name);
  if (!group) return undefined;
  const { name, containers } = group;
  return {
    name,
    containers,
    icon: Containers,
    stream: `/api/groups/${encodeURIComponent(name)}/logs/stream`,
    holds: (c) => c.customGroup === name,
  };
});
</script>
<route lang="yaml">
meta:
  menu: group
</route>
