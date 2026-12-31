<template>
  <PageWithLinks>
    <CollapsibleSection v-model="hostsCollapsed" :title="$t('label.hosts')" :count="Object.keys(hosts).length">
      <HostList />
    </CollapsibleSection>

    <CollapsibleSection v-model="containersCollapsed" :title="$t('label.apps')" :count="dashboardApps.length">
      <template #actions>
        <ContainerUpdatesButton v-if="showUpdates" />
        <ContainerColumnPicker
          v-if="table"
          class="max-md:hidden"
          :columns="table.pickableColumns"
          v-model:hidden="hiddenColumns"
          v-model:average="movingAverage"
        />
        <div class="join max-md:hidden">
          <button
            class="icon-btn btn join-item btn-xs"
            :class="statMode === 'chart' ? 'btn-active' : 'btn-ghost'"
            :aria-pressed="statMode === 'chart'"
            @click="statMode = 'chart'"
          >
            <ph:chart-bar />
          </button>
          <button
            class="icon-btn btn join-item btn-xs"
            :class="statMode === 'progress' ? 'btn-active' : 'btn-ghost'"
            :aria-pressed="statMode === 'progress'"
            @click="statMode = 'progress'"
          >
            <!-- Drawn horizontal rather than rotated: icon-btn owns the glyph's
                 transform for its spring, so a rotate class never applied. -->
            <ph:chart-bar-horizontal />
          </button>
        </div>
      </template>
      <ContainerTable
        ref="table"
        :apps="dashboardApps"
        v-model:stat-mode="statMode"
        v-model:hidden-columns="hiddenColumns"
        v-model:average="movingAverage"
      />
    </CollapsibleSection>
  </PageWithLinks>
</template>

<script lang="ts" setup>
import type { App } from "@/models/appKey";
import { hiddenColumns, movingAverage } from "@/stores/settings";

const { t } = useI18n();
const { hosts } = useHosts();

const { apps, ready } = storeToRefs(useContainerStore()) as unknown as { apps: Ref<App[]>; ready: Ref<boolean> };

const dashboardApps = computed(() =>
  apps.value.filter(
    ({ copies }) => showAllContainers.value || copies.some((c) => c.state === "running" || c.state === "restarting"),
  ),
);

// Updating many containers at once is an action, so none of it exists when
// actions are off. Kubernetes rolls out images itself.
const showUpdates = updatesVisible();

const statMode = useStorage<"chart" | "progress">("DOZZLE_TABLE_STAT_MODE", "chart");
const table = useTemplateRef("table");
const hostsCollapsed = useStorage("DOZZLE_HOSTS_COLLAPSED", false);
const containersCollapsed = useStorage("DOZZLE_CONTAINERS_COLLAPSED", false);

watchEffect(() => {
  if (ready.value) {
    setTitle(t("title.dashboard", { count: dashboardApps.value.length }));
  }
});
</script>
