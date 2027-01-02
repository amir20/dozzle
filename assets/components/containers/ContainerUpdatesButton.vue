<template>
  <!-- Quiet until there is something to do: in automatic mode a current
       dashboard only gets an icon to check again now, rather than waiting for
       the next automatic check. Manual mode never reaches a registry on its
       own, so it spells the check out. -->
  <button
    v-if="count > 0 || running"
    type="button"
    class="btn btn-xs btn-ghost gap-1.5"
    :aria-label="label"
    @click="open"
  >
    <span class="bg-info/10 text-info flex size-4 items-center justify-center rounded-full">
      <span v-if="running" class="loading loading-spinner size-2.5"></span>
      <mdi:arrow-up class="size-3" v-else />
    </span>
    <span class="font-mono">{{ running ? $t("updates.running") : label }}</span>
  </button>
  <button
    v-else-if="config.imageCheckMode === 'manual'"
    type="button"
    class="btn btn-xs btn-ghost gap-1.5"
    :disabled="checking"
    @click="checkAll(true)"
  >
    <span v-if="checking" class="loading loading-spinner size-3"></span>
    <mdi:update v-else class="size-3.5 opacity-60" />
    {{ checking ? $t("toolbar.checking-for-updates") : $t("toolbar.check-for-updates") }}
  </button>
  <button
    v-else
    type="button"
    class="icon-btn btn btn-xs btn-ghost"
    :disabled="checking"
    :title="checking ? $t('toolbar.checking-for-updates') : $t('toolbar.check-for-updates')"
    :aria-label="checking ? $t('toolbar.checking-for-updates') : $t('toolbar.check-for-updates')"
    @click="checkAll(true)"
  >
    <span v-if="checking" class="loading loading-spinner size-3"></span>
    <mdi:update v-else class="size-3.5 opacity-60" />
  </button>
</template>

<script lang="ts" setup>
import { Container } from "@/models/Container";
import { canUpdate } from "@/composable/containers/imageUpdate";
import { ContainerUpdatesDrawer } from "@/components/shell/drawers";

// Every container, not just the rows the dashboard filter shows, so the count
// matches what the drawer lists.
const { containers } = storeToRefs(useContainerStore()) as unknown as { containers: Ref<Container[]> };
const { checkAll, checking, hasUpdate } = useImageUpdates();
const { running, hold } = useBulkUpdate();
const showDrawer = useDrawer();

// `all` is for a list that already says how many there are.
const { all = false } = defineProps<{ all?: boolean }>();
const { t } = useI18n();
const label = computed(() => {
  if (!all) return t("updates.count", count.value);
  const any = containers.value.some((c) => hasUpdate(c) && canUpdate(c));
  return any ? t("updates.update-all") : t("toolbar.show-all");
});

const count = computed(() => containers.value.filter(hasUpdate).length);

onMounted(() => checkAll());

// Watched for as long as the dashboard is up, so a job started by the schedule
// or another tab shows here and the drawer can be opened to follow it. Let go of while
// the tab is hidden: over plain HTTP all tabs share the browser's six connections.
watch(
  useDocumentVisibility(),
  (now, _, onCleanup) => {
    if (now === "visible") onCleanup(hold());
  },
  { immediate: true },
);

function open() {
  showDrawer(ContainerUpdatesDrawer, {}, "lg");
}
</script>
