<template>
  <Popover v-bind="$attrs" hover sheet placement="bottom-end" panel-class="log-menu-panel">
    <template #trigger>
      <button
        type="button"
        class="icon-btn btn btn-ghost btn-sm w-8 px-0 pointer-coarse:h-11"
        :aria-label="$t('label.more-options')"
        data-testid="log-actions"
      >
        <mdi:dots-vertical class="size-4" />
      </button>
    </template>
    <ul class="menu log-menu w-full p-0">
      <li v-if="!isMobile" class="section">{{ $t("toolbar.section-logs") }}</li>
      <!-- A phone has its button right beside this menu. -->
      <li v-if="!isMobile">
        <button type="button" @click="showSearch = true">
          <mdi:magnify /> {{ $t("toolbar.search") }}
          <KeyShortcut char="f" :modifiers="['mod']" />
        </button>
      </li>
      <GoToTimeRow v-if="isMobile" />
      <li v-if="pin">
        <button type="button" @click="pinned = !pinned">
          <ph:map-pin-simple-fill v-if="pinned" class="text-secondary" />
          <ph:map-pin-simple v-else />
          {{ pinned ? $t("toolbar.unpin") : $t("toolbar.pin") }}
          <KeyShortcut char="p" />
        </button>
      </li>
      <li v-if="pin && canAlertOn(pin)">
        <button type="button" @click="alertDialog?.open(pin)" data-testid="app-alert">
          <mdi:bell-outline />
          <span class="max-w-64 truncate">{{ $t("app-alert.title", { name: alertTargetFor(pin).name }) }}</span>
        </button>
      </li>
      <li>
        <button type="button" @click="clear()">
          <mdi:trash-can-outline /> {{ $t("toolbar.clear") }}
          <KeyShortcut char="l" :modifiers="['shift', 'mod']" />
        </button>
      </li>
      <li v-if="canAnalyze">
        <button type="button" @click="openAnalytics()">
          <ph:file-sql /> {{ $t("analytics.title") }}
          <KeyShortcut char="s" />
        </button>
      </li>

      <!-- The filter chip beside this menu carries these, except on a phone. -->
      <template v-if="isMobile">
        <li class="section">{{ $t("toolbar.section-filters") }}</li>
        <LogFilterRows />
      </template>

      <!-- Only a merged stream mixes containers and hosts in one column, so these
           two toggles have nowhere else to live. -->
      <li class="section">{{ $t("toolbar.section-display") }}</li>
      <li>
        <button type="button" @click="showContainerName = !showContainerName">
          <mdi:check class="w-4" v-if="showContainerName" />
          <div v-else class="w-4"></div>
          {{ $t("toolbar.show-container-name") }}
        </button>
      </li>
      <li>
        <button type="button" @click="showHostname = !showHostname">
          <mdi:check class="w-4" v-if="showHostname" />
          <div v-else class="w-4"></div>
          {{ $t("toolbar.show-hostname") }}
        </button>
      </li>

      <LogVolumeRow />
      <LogExportRows :containers :name />

      <LogMenuSection
        v-if="workload || scalable || bulkRows.length"
        :title="workload || scalable ? $t('toolbar.section-workload') : $t('toolbar.section-containers')"
      >
        <template #icon><octicon:container-24 /></template>
        <li v-for="plan in bulkRows" :key="plan.action">
          <button @click="$event.shiftKey ? runPending(plan) : (pending = plan)" :disabled="!!running">
            <span v-if="running === plan.action" class="loading loading-spinner loading-xs"></span>
            <component v-else :is="icons[plan.action]" />
            {{ $t(`toolbar.${plan.action}-all${shift ? "-now" : ""}`) }}
          </button>
        </li>
        <li v-if="workload">
          <button @click="rolloutRestart(workload)" :disabled="restarting">
            <carbon:renew :class="{ 'animate-spin': restarting, 'text-secondary': restarting }" />
            {{ $t("toolbar.rollout-restart", { kind: workload.kind }) }}
          </button>
        </li>
        <li v-if="scalable">
          <button @click="scaleDialog?.open()" data-testid="scale-service">
            <carbon:arrows-vertical />
            {{ $t("toolbar.scale-service") }}
          </button>
        </li>
      </LogMenuSection>
    </ul>
  </Popover>

  <!-- Outside the hover menu, which closes on pointer leave and would take the dialog with it. -->
  <ScaleServiceDialog v-if="scalable" ref="scaleDialog" :service="scalable.service" :global="scalable.global" />
  <ContainerActionConfirm v-model:plan="pending" skip-hint @confirm="runPending" />
  <AppAlertDialog ref="alertDialog" />
</template>

<script lang="ts" setup>
import type { Shortcut } from "@/composable/ui/keys";
import type { K8sWorkload } from "@/composable/containers/rolloutRestart";
import type { Service } from "@/models/Stack";
import type { Container } from "@/models/Container";
import type { BulkAction, BulkPlan } from "@/composable/containers/bulkContainerActions";
import type { Component } from "vue";
import CarbonRestart from "~icons/carbon/restart";
import CarbonStopFilledAlt from "~icons/carbon/stop-filled-alt";
import CarbonPlay from "~icons/carbon/play";
import MdiChartBoxOutline from "~icons/mdi/chart-box-outline";
import MdiNotificationClearAll from "~icons/mdi/notification-clear-all";
import { alertTargetFor, canAlertOn } from "@/composable/notifications/alertForm";
import AppAlertDialog from "@/components/notifications/AppAlertDialog.vue";
// Drawer-only, and it drags in apache-arrow; loading it eagerly put both on every log view.
const LogAnalytics = defineAsyncComponent(() => import("@/components/logs/LogAnalytics.vue"));

defineOptions({ inheritAttrs: false });

const { showSearch } = useSearchFilter();
const emit = defineEmits<{ clear: [] }>();
const clear = () => emit("clear");

// A k8s workload adds a rollout restart and a replicated swarm service a scale;
// every other merged view leaves both unset.
const { name, workload, service, pin } = defineProps<{
  name?: string;
  workload?: K8sWorkload;
  service?: Service;
  /** A copy of the app to pin or set alerts for. Unset for a group, which has no row in the sidebar to pin. */
  pin?: Container;
}>();
const pinned = usePinnedContainer(() => pin!);
const { restarting, rolloutRestart } = useRolloutRestart();
const scalable = computed(() => scalableService(service));
const scaleDialog = useTemplateRef("scaleDialog");
const alertDialog = useTemplateRef<InstanceType<typeof AppAlertDialog>>("alertDialog");

const { showHostname, showContainerName, containers, hasComplexLogs } = useLoggingContext();

const showDrawer = useDrawer();
const openAnalytics = () => showDrawer(LogAnalytics, { containers: toValue(containers), name }, "lg");
// hasComplexLogs outlives the containers that set it, and the drawer needs at least one.
const canAnalyze = computed(() => hasComplexLogs.value && toValue(containers).length > 0);

useLetterShortcut("s", openAnalytics, canAnalyze);
useLetterShortcut(
  "p",
  () => (pinned.value = !pinned.value),
  () => !!pin,
);

const { t } = useI18n();

// What this view offers the command palette, with the keys that do the same here.
if (isViewContextOwner()) {
  provideViewCommands(() => [
    ...(canAnalyze.value
      ? [
          {
            id: "view.analytics",
            section: "view" as const,
            icon: MdiChartBoxOutline,
            title: t("command-palette.open-analytics"),
            keywords: "analytics sql query table duckdb",
            shortcut: { key: "s" } satisfies Shortcut,
            perform: openAnalytics,
          },
        ]
      : []),
    {
      id: "view.clear",
      section: "view" as const,
      icon: MdiNotificationClearAll,
      title: t("command-palette.clear-logs"),
      keywords: "clear empty reset logs",
      shortcut: { key: "l", modifiers: ["shift", "mod"] } satisfies Shortcut,
      perform: clear,
    },
  ]);
}

// Restart, stop and start for every container in the view, behind a confirm.
const icons: Record<BulkAction, Component> = { restart: CarbonRestart, stop: CarbonStopFilledAlt, start: CarbonPlay };
const { available, running, run } = useBulkContainerActions(containers);
const bulkRows = computed(() => (config.enableActions ? available.value : []));

const pending = shallowRef<BulkPlan>();
// Shift+click skips the confirm, so the menu says so while shift is down.
const shift = useKeyModifier("Shift");

function runPending(plan: BulkPlan) {
  run(bulkReplan(plan, toValue(containers)));
}
</script>
