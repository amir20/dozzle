<template>
  <LogPage :app />
</template>

<script lang="ts" setup>
import { labelStream } from "@/composable/containers/logGroup";
import Stack from "~icons/ph/stack";

const route = useRoute("/stack/[name]");
const { stacks } = storeToRefs(useSwarmStore());

const app = useLogGroup(() => {
  const stack = stacks.value.find((s) => s.name === route.params.name);
  if (!stack) return undefined;
  const { name, containers } = stack;
  return { name, containers, icon: Stack, stream: labelStream("com.docker.stack.namespace", name) };
});
</script>
<route lang="yaml">
meta:
  menu: swarm
</route>
