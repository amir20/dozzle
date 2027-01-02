<template>
  <LogPage :app />
</template>

<script lang="ts" setup>
import Computer from "~icons/ph/computer-tower";

const route = useRoute("/host/[id]");
const { containersByHost } = storeToRefs(useContainerStore());
const { hosts } = useHosts();

const app = useLogGroup(() => {
  const host = hosts.value[route.params.id];
  if (!host) return undefined;
  return {
    name: host.name,
    containers: containersByHost.value[host.id]?.filter((c) => c.state === "running") ?? [],
    icon: Computer,
    stream: `/api/hosts/${host.id}/logs/stream`,
    hosts: new Set([host.id]),
  };
});
</script>
<route lang="yaml">
meta:
  menu: host
</route>
