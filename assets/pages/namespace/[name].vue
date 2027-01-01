<template>
  <LogPage :app />
</template>

<script lang="ts" setup>
import { labelStream } from "@/composable/containers/logGroup";
import Stack from "~icons/ph/stack";

const route = useRoute("/namespace/[name]");
const { namespaces } = storeToRefs(useK8sStore());

const app = useLogGroup(() => {
  const namespace = namespaces.value.find((ns) => ns.name === route.params.name);
  if (!namespace) return undefined;
  const { name, containers } = namespace;
  return { name, containers, icon: Stack, stream: labelStream("@k8s.namespace", name) };
});
</script>
<route lang="yaml">
meta:
  menu: k8s
</route>
