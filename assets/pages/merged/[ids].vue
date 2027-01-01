<template>
  <LogPage
    :app
    title="Merged Logs"
    :missing="{ title: $t('error.container-not-found'), hint: $t('error.container-not-found-hint') }"
  />
</template>

<script lang="ts" setup>
import type { Container } from "@/models/Container";
import { containersStreamUrl } from "@/composable/logs/eventStreams";
import Containers from "~icons/octicon/container-24";

const route = useRoute("/merged/[ids]");
const { allContainersById } = storeToRefs(useContainerStore());

// A container the store has dropped (removed, or replaced by a compose recreate)
// stays as the last object seen, so the view and its stream carry on and its stop
// still reads in the log. An id that never resolved, from a stale link, is left out.
// Plain map, not reactive: it only remembers, it never triggers.
const lastSeen = new Map<string, Container>();
const app = useLogGroup(() => {
  const containers = String(route.params.ids)
    .split(",")
    .flatMap((id) => {
      const container = allContainersById.value[id] ?? lastSeen.get(id);
      if (!container) return [];
      lastSeen.set(id, container);
      return [container];
    });
  if (containers.length === 0) return undefined;
  const picked = new Set(containers.map((c) => `${c.host} ${c.name}`));
  return {
    key: "/merged",
    name: [...new Set(containers.map((c) => c.name))].join(", "),
    containers,
    icon: Containers,
    stream: containersStreamUrl(containers),
    // Only what ran under the names picked, not every copy of their apps.
    holds: (c) => picked.has(`${c.host} ${c.name}`),
  };
});
</script>
<route lang="yaml">
meta:
  menu: host
</route>
