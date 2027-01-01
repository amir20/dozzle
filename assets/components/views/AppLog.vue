<template>
  <ScrollableView :scrollable="scrollable">
    <template #header>
      <!-- One header or the other: going from one copy to two must not touch the log below. -->
      <ContainerLogHeader v-if="only" :container="only" :time-range="timeRange" @clear="viewer?.clear()" />
      <div v-else class="@container mx-2 flex items-center gap-1 md:ms-4 md:gap-2">
        <!-- The same row ContainerTitle draws for one copy, so the page keeps its shape. -->
        <div class="flex min-w-0 text-sm sm:items-center sm:gap-2" :class="{ 'max-sm:flex-col max-sm:py-1.5': about }">
          <div class="breadcrumbs ms-0 min-w-0 overflow-x-visible p-0 font-mono">
            <ul class="ps-0">
              <li v-if="hostLabel" class="font-thin max-md:hidden">{{ hostLabel }}</li>
              <li class="min-w-0">
                <div class="min-w-0">
                  <AppMenu :app>
                    <button
                      type="button"
                      class="btn btn-ghost btn-xs md:btn-sm flex max-w-full min-w-0 items-center gap-1.5 px-1.5"
                    >
                      <ContainerIcon
                        v-if="about"
                        :state="about.lead.state"
                        :health="about.lead.health"
                        :slug="about.lead.icon"
                        class="size-4 shrink-0"
                      />
                      <component v-else :is="app.group?.icon" class="size-4 shrink-0" />
                      <span class="truncate">{{ app.name }}</span>
                      <span class="text-base-content/50 shrink-0 text-xs tabular-nums">
                        <template v-if="app.group">
                          <span class="max-sm:hidden">{{ $t("label.container", app.copies.length) }}</span>
                          <span class="sm:hidden">{{ app.copies.length }}</span>
                        </template>
                        <template v-else>×{{ app.copies.length }}</template>
                      </span>
                      <mdi:chevron-down class="text-base-content/50 shrink-0" />
                    </button>
                  </AppMenu>
                </div>
              </li>
            </ul>
          </div>
          <div
            v-if="about"
            class="text-base-content/60 flex h-6 min-w-0 items-center gap-2 font-mono text-xs empty:hidden max-sm:ps-6.5"
          >
            <span
              v-if="about.trouble"
              class="text-base-content/80 flex min-w-0 items-center gap-1 font-sans font-medium"
              data-testid="trouble"
            >
              <mdi:alert-circle-outline
                class="size-3.5 shrink-0"
                :class="about.trouble === 'restarting' ? 'text-orange' : 'text-red'"
              />
              <span class="truncate">{{ troubleText($t, about, app) }}</span>
            </span>
            <bdi v-if="about.version" class="truncate" data-testid="version">{{ about.version }}</bdi>
            <ContainerUpdateDot v-if="about.update" :container="about.update" />
          </div>
        </div>
        <!-- Says that the log is not whole, and brings the rest back. -->
        <button
          v-if="hiddenCount"
          type="button"
          class="btn btn-ghost btn-sm bg-base-content/10 me-auto h-7 min-h-7 shrink-0 gap-1.5 px-2 font-normal pointer-coarse:h-11"
          :title="$t('toolbar.show-all')"
          :aria-label="`${$t('toolbar.copies-hidden', { count: hiddenCount })}. ${$t('toolbar.show-all')}`"
          data-testid="copies-hidden"
          @click="page.hiddenCopies.value = new Set()"
        >
          <mdi:eye-off-outline class="size-4" />
          <span class="text-xs sm:hidden">{{ hiddenCount }}</span>
          <span class="text-xs max-sm:hidden">{{ $t("toolbar.copies-hidden", { count: hiddenCount }) }}</span>
          <mdi:close class="size-3.5 opacity-60" />
        </button>
        <LastVisitJump />
        <!-- On a phone the name, and what is wrong, need the room more. -->
        <MultiContainerStat
          class="ms-auto"
          :class="{ 'max-sm:hidden': hiddenCount || about?.trouble }"
          :containers="app.copies"
        />
        <LogFilterMenu v-if="!isMobile" />
        <MultiContainerActionToolbar
          :class="{ 'max-sm:ms-auto': about?.trouble }"
          :name="app.group ? app.name : appFileName(app)"
          :pin="app.group ? undefined : app.copies[0]"
          :service
          :workload
          @clear="viewer?.clear()"
        />
      </div>
      <GoToTimeDialog />
      <LogVolumeStrip v-if="showLogVolume && fitsVolumeStrip" :app />
    </template>
    <template #default>
      <ViewerWithSource
        ref="viewer"
        :stream-source="stream"
        :entity="app"
        :visible-keys="visibleKeys"
        :decorate="decorate"
      />
    </template>
  </ScrollableView>
</template>

<script lang="ts" setup>
import ViewerWithSource from "@/components/logs/ViewerWithSource.vue";
import type { ComponentExposed } from "vue-component-type-helpers";
import { type TimeRange } from "@/composable/logs/timeRange";
import { showLogVolume } from "@/stores/settings";
import type { App } from "@/models/appKey";
import { appFileName, appStatus, troubleText } from "@/models/appStatus";
import { appPageKey } from "@/composable/logs/appPage";
import { partsOf } from "@/composable/containers/pastContainers";
import type { LogEntry, LogMessage } from "@/models/LogEntry";
import { markReplaced } from "@/composable/logs/replacedContainers";
import { visibleKeysForContainer } from "@/composable/app/storage";

const {
  app,
  scrollable = false,
  timeRange = { kind: "live" },
} = defineProps<{ app: App; scrollable?: boolean; timeRange?: TimeRange }>();

const page = inject(appPageKey)!;
const { past } = page;
const stream = (app: Ref<App>) => useAppStream(app, page.hiddenIds);
const viewer = useTemplateRef<ComponentExposed<typeof ViewerWithSource>>("viewer");
const hiddenCount = computed(() => app.copies.filter((c) => page.hiddenIds.value.has(c.id)).length);
const only = computed(() => (!app.group && app.copies.length === 1 ? app.copies[0] : undefined));

// What one copy's header says of it, as far as it is true of them all. A group is not one thing.
const { hasUpdate } = useImageUpdates();
const about = computed(() => {
  if (app.group) return undefined;
  const [version, ...others] = new Set(app.copies.map(runningVersion));
  return {
    ...appStatus(app),
    version: others.length ? undefined : version,
    update: updatesVisible() ? app.copies.find(hasUpdate) : undefined,
  };
});

// Several hosts means the name alone does not say where this runs, as in ContainerTitle.
const hostLabel = computed(() => {
  const labels = new Set(app.copies.map((c) => c.hostLabel));
  const [label] = labels;
  return config.hosts.length > 1 && labels.size === 1 && label !== app.name ? label : undefined;
});

// A container is replaced by one of its own app, never by another of the group.
const parts = computed(() => partsOf(app, past.value));
const decorate = (messages: LogEntry<LogMessage>[]) =>
  parts.value.reduce((lines, part) => markReplaced(lines, part.app, part.past), messages);

// What one Swarm service or Kubernetes workload can do as a whole.
const service = computed(() => (app.group && !app.group.whole ? undefined : swarmService(app.copies)));
const workload = computed(() => (app.group && !app.group.whole ? undefined : sharedWorkload(app.copies)));

// With one copy its fields apply to every line, so those of the copy it replaced keep theirs.
const byContainer = useVisibleKeysByContainer();
const visibleKeys = computed(() => (only.value ? visibleKeysForContainer(only.value) : byContainer));

// The copies of a global Swarm service all go by the service's name, so the host tells them apart.
const byHost = computed(
  () =>
    !app.group && new Set(app.copies.map((c) => c.host)).size > 1 && new Set(app.copies.map((c) => c.name)).size === 1,
);

const context = provideLoggingContext(
  toRef(() => app.copies),
  {
    showContainerName: !only.value && !byHost.value,
    showHostname: byHost.value || (app.group?.hosts?.size ?? 0) > 1,
    timeRange: toRef(() => timeRange),
  },
);
Object.assign(context, page.filters);
onBeforeUnmount(() => (page.filters = { streamConfig: context.streamConfig, levels: context.levels }));
// Names tell copies apart, so they come and go with the second copy. The menu can still flip it.
watch([() => !only.value, byHost], ([several, hosts], [, before]) => {
  context.showContainerName = several && !hosts;
  if (hosts !== before) context.showHostname = hosts;
});
</script>
