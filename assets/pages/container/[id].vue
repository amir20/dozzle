<template>
  <Search />
  <ContainerLog :id show-title :scrollable="pinnedLogs.length > 0" :time-range="timeRange" v-if="currentContainer" />
  <!-- Gone: a successor the page jumps to at once wins, then what Cloud or this Dozzle
       remembers. A delayed redirect only offers the jump, so the old logs stay on screen. -->
  <RemovedContainerLog
    v-else-if="removedMode && !(successor && automaticRedirect === 'instant')"
    :key="id"
    :id
    :removed
    :cloud="removedMode === 'cloud'"
    :scrollable="pinnedLogs.length > 0"
    @loaded="onLoaded"
  />
  <NotFound v-else-if="ready" :title="$t('error.container-not-found')" :hint="$t('error.container-not-found-hint')">
    <template #icon><octicon:container-24 class="size-5" /></template>
    <!-- Linking now can't bring this one back, so the offer is for the next removal. -->
    <template #actions v-if="!cloudAvailable && config.enableCloud && config.canLinkCloud">
      <RouterLink to="/settings/cloud" class="link link-hover text-base-content/60 flex items-center gap-1 text-xs">
        <mdi:cloud-outline class="text-info size-3.5" />
        {{ cloudConfig?.linked ? $t("error.removed-logs-stream") : $t("error.removed-logs-connect") }}
      </RouterLink>
    </template>
  </NotFound>
</template>

<script lang="ts" setup>
import { useRemovedContainer } from "@/composable/containers/removedContainer";
import { type Container } from "@/models/Container";
import { parseSince } from "@/composable/logs/timeRange";
import { useCloudSearchHandoff } from "@/composable/cloud/cloudLogSearch";
import { useCloudConfig } from "@/composable/cloud/cloudConfig";
import config from "@/stores/config";
const route = useRoute("/container/[id]");
const id = toRef(() => route.params.id);
// A relative start ("last 15m") resolves when the query changes, not on every
// render, so the stream's URL stays put while the view is open.
const timeRange = computed(() => parseSince(route.query.since));
const containerStore = useContainerStore();
const currentContainer = containerStore.currentContainer(id);
const { ready } = storeToRefs(containerStore);
// Only the columns on screen: one hidden because this view already streams it leaves the pane full width.
const pinnedLogs = useVisiblePinnedLogs();
const { containers: allContainers } = storeToRefs(containerStore) as unknown as { containers: Ref<Container[]> };
const { showToast } = useToast();
const { t } = useI18n();
const router = useRouter();

const { removed, removedMode, onLoaded } = useRemovedContainer(id);
const { available: cloudAvailable } = useCloudSearchHandoff();
const { cloudConfig } = useCloudConfig();

watchEffect(() => {
  if (ready.value) {
    if (currentContainer.value) {
      setTitle(currentContainer.value.name);
    } else if (removed.value) {
      setTitle(removed.value.name);
    } else {
      setTitle("Not Found");
    }
  }
});

// The store drops a container once its host's next list no longer carries it, and a
// recreate (update, compose up) removes the old container before starting the new one,
// so the list that brings the successor is the same one that drops the container on
// screen. The page holds on to the last one it saw so it can still find the successor.
// Only this one object is kept, and only while the page is mounted.
const lastSeen = shallowRef<Container>();
watch(
  currentContainer,
  (c) => {
    if (c) lastSeen.value = c;
  },
  { immediate: true },
);
const redirectFrom = computed(
  () => currentContainer.value ?? (lastSeen.value?.id === id.value ? lastSeen.value : undefined),
);

// Only follow a container the user watched stop. Opening one that was already stopped is
// a deliberate choice to read its logs, so it must not bounce to the newer one.
// Keyed by id rather than a boolean so switching routes can't carry it over.
const sawRunningId = ref<string>();
watchEffect(() => {
  if (currentContainer.value?.state === "running") sawRunningId.value = currentContainer.value.id;
});

// An update renames the outgoing container to <name>-dozzle-old-<short id>
// (swap.OldName) before its replacement takes the name, so the one on screen no
// longer shares a name with its successor.
const originalName = (name: string) => name.replace(/-dozzle-old-[0-9a-f]{12}$/, "");

const redirectTrigger = ref(false);
watch(currentContainer, () => (redirectTrigger.value = false));

// The container that replaced the one on screen, when the page should follow it.
const successor = computed(() => {
  if (automaticRedirect.value === "none") return undefined;
  const from = redirectFrom.value;
  if (!from) return undefined;
  if (sawRunningId.value !== from.id) return undefined;
  if (from.state === "running") return undefined;
  if (Date.now() - +from.finishedAt > 5 * 60 * 1000) return undefined;

  return allContainers.value
    .filter((c) => c.startedAt > from.startedAt && c.name === originalName(from.name) && c.host === from.host)
    .sort((a, b) => +a.created - +b.created)[0];
});

watchEffect(() => {
  if (redirectTrigger.value) return;
  const nextContainer = successor.value;
  if (!nextContainer) return;

  if (automaticRedirect.value === "delayed") {
    redirectTrigger.value = true;
    showToast(
      {
        title: t("alert.similar-container-found.title"),
        message: t("alert.similar-container-found.message", { containerId: escapeHtml(nextContainer.id) }),
        type: "info",
        action: {
          label: t("button.cancel"),
          handler: () => {
            showToast(
              {
                title: t("alert.redirected.title"),
                message: t("alert.redirected.message", { containerId: escapeHtml(nextContainer.id) }),
                type: "info",
              },
              { expire: 5000 },
            );
            router.push({ name: "/container/[id]", params: { id: nextContainer.id } });
          },
        },
      },
      { timed: 4000 },
    );
  } else {
    router.push({ name: "/container/[id]", params: { id: nextContainer.id } });
    showToast(
      {
        title: t("alert.redirected.title"),
        message: t("alert.redirected.message", { containerId: escapeHtml(nextContainer.id) }),
        type: "info",
      },
      { expire: 3000 },
    );
  }
});
</script>
<route lang="yaml">
meta:
  menu: host
</route>
