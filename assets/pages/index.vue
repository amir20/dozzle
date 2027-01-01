<template>
  <PageWithLinks>
    <AllGood v-if="allGood" :reviewed="allGood" @click="trackUsage('home.attention')" />
    <!-- Its room while Cloud is asked, so the page does not move once it answers. -->
    <div
      v-else-if="waiting && !broken.length"
      class="rounded-box border-base-content/10 bg-base-100 h-13 animate-pulse border"
      aria-hidden="true"
      data-testid="findings-waiting"
    ></div>
    <CollapsibleSection
      v-if="broken.length"
      :title="$t('label.needs-attention')"
      :count="broken.length"
      @click="track('home.attention', $event)"
    >
      <AttentionList :items="broken" />
    </CollapsibleSection>

    <CollapsibleSection
      v-if="updates.length"
      v-model="updatesCollapsed"
      :title="$t('label.updates-waiting')"
      :count="updates.length"
      @click="track('home.updates', $event)"
    >
      <template #actions>
        <ContainerUpdatesButton all />
      </template>
      <UpdatesWaiting :updates="updates" />
    </CollapsibleSection>

    <CollapsibleSection
      v-model="hostsCollapsed"
      :title="$t('label.hosts')"
      :count="Object.keys(hosts).length"
      @click="track('home.hosts', $event)"
    >
      <HostList />
    </CollapsibleSection>

    <CollapsibleSection
      v-model="containersCollapsed"
      :title="$t('label.apps')"
      :count="dashboardApps.length"
      @click="track('home.apps', $event)"
    >
      <template #actions>
        <ContainerUpdatesButton v-if="showUpdates && !updates.length" />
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
            :title="$t('label.usage-over-time')"
            :aria-label="$t('label.usage-over-time')"
            @click="statMode = 'chart'"
          >
            <ph:chart-bar />
          </button>
          <button
            class="icon-btn btn join-item btn-xs"
            :class="statMode === 'progress' ? 'btn-active' : 'btn-ghost'"
            :aria-pressed="statMode === 'progress'"
            :title="$t('label.current-usage')"
            :aria-label="$t('label.current-usage')"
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
import { isStopped } from "@/models/Container";
import type { App } from "@/models/appKey";
import type { UsageKey } from "@/composable/app/usage";
import { attention } from "@/composable/containers/attention";
import { useHomeFindings, withFindings } from "@/composable/containers/homeFindings";
import { hiddenColumns, movingAverage } from "@/stores/settings";

const { t } = useI18n();
const { hosts } = useHosts();

const { apps, ready } = storeToRefs(useContainerStore()) as unknown as { apps: Ref<App[]>; ready: Ref<boolean> };

const dashboardApps = computed(() =>
  apps.value.filter(({ copies }) => showAllContainers.value || copies.some((c) => !isStopped(c))),
);

// Updating many containers at once is an action, so none of it exists when
// actions are off. Kubernetes rolls out images itself.
const showUpdates = updatesVisible();
const { hasUpdate, isDismissed } = useImageUpdates();
const updates = computed(() =>
  showUpdates
    ? apps.value
        .map((app) => ({ app, waiting: app.copies.filter((c) => hasUpdate(c) && !isDismissed(c)) }))
        .filter(({ waiting }) => waiting.length)
    : [],
);

const now = useNow({ scheduler: (tick) => useIntervalFn(tick, 10_000) });
const { findings, clearSince, waiting } = useHomeFindings();
const broken = computed(() =>
  withFindings(attention(apps.value, Object.values(hosts.value), +now.value), apps.value, findings.value),
);
// A host that is away may have anything wrong with it.
const allGood = computed(() =>
  !broken.value.length && Object.values(hosts.value).every((host) => host.available) ? clearSince.value : undefined,
);

// Which parts of the page people use. Only a press on something counts, not a click beside it.
function track(key: UsageKey, { target }: MouseEvent) {
  if ((target as Element).closest("a, button, input, th")) trackUsage(key);
}

const statMode = useStorage<"chart" | "progress">("DOZZLE_TABLE_STAT_MODE", "chart");
const table = useTemplateRef("table");
const updatesCollapsed = useStorage("DOZZLE_UPDATES_COLLAPSED", false);
const hostsCollapsed = useStorage("DOZZLE_HOSTS_COLLAPSED", false);
const containersCollapsed = useStorage("DOZZLE_CONTAINERS_COLLAPSED", false);

watchEffect(() => {
  if (ready.value) {
    setTitle(t("title.dashboard", { count: dashboardApps.value.length }));
  }
});
</script>
