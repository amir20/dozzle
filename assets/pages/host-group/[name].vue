<template>
  <LogPage
    :app
    :title="`${route.params.name} group`"
    :missing="{ title: $t('error.host-group-not-found', { name: isolate(route.params.name) }) }"
  />
</template>

<script lang="ts" setup>
import Computer from "~icons/ph/computer-tower";

const route = useRoute("/host-group/[name]");
const { containersByHost } = storeToRefs(useContainerStore());
const { hosts } = useHosts();

const app = useLogGroup(() => {
  const { name } = route.params;
  const ids = Object.values(hosts.value).flatMap((h) => (h.group === name ? [h.id] : []));
  if (ids.length === 0) return undefined;
  return {
    name,
    containers: ids.flatMap((id) => containersByHost.value[id]?.filter((c) => c.state === "running") ?? []),
    icon: Computer,
    stream: `/api/host-groups/${encodeURIComponent(name)}/logs/stream`,
    hosts: new Set(ids),
  };
});
</script>
<route lang="yaml">
meta:
  menu: host
</route>
