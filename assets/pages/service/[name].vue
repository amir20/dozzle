<template>
  <LogPage v-if="!forwarding" :app />
</template>

<script lang="ts" setup>
import { labelStream } from "@/composable/containers/logGroup";
import Stack from "~icons/ph/stack-simple";

const route = useRoute("/service/[name]");
const { services } = storeToRefs(useSwarmStore());

const LABEL = "com.docker.swarm.service.name";
// Two clusters can each have a service of this name, which are then two apps.
const forwarding = useForwardToApp((c) => !!route.params.name && c.labels[LABEL] === route.params.name);

const app = useLogGroup(() => {
  const { name } = route.params;
  const containers = services.value.filter((s) => s.name === name).flatMap((s) => s.containers);
  if (containers.length === 0) return undefined;
  return { name, containers, icon: Stack, whole: true, stream: labelStream(LABEL, name) };
});
</script>
<route lang="yaml">
meta:
  menu: swarm
</route>
