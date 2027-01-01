<template>
  <LogPage v-if="!forwarding" :app />
</template>

<script lang="ts" setup>
import { labelStream } from "@/composable/containers/logGroup";
import { getK8sOwnerRefs } from "@/stores/k8s";
import Stack from "~icons/ph/stack-simple";

const route = useRoute("/owner/[name]");
const { owners } = storeToRefs(useK8sStore());
const ownerKey = computed(() => {
  try {
    return decodeURIComponent(String(route.params.name));
  } catch {
    return String(route.params.name);
  }
});

// Each container of its pods is an app, so a pod with several has no one app to go to.
const forwarding = useForwardToApp((c) => getK8sOwnerRefs(c).some((o) => o.key === ownerKey.value));

const app = useLogGroup(() => {
  const owner = owners.value.find((o) => o.key === ownerKey.value);
  if (!owner) return undefined;
  const { kind, name, label, containers } = owner;
  return { name: `${kind}/${name}`, containers, icon: Stack, whole: true, stream: labelStream(label, "true") };
});
</script>
<route lang="yaml">
meta:
  menu: k8s
</route>
