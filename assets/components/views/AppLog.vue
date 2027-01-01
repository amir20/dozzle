<template>
  <ScrollableView :scrollable="scrollable">
    <template #header>
      <!-- One header or the other: going from one copy to two must not touch the log below. -->
      <ContainerLogHeader v-if="only" :container="only" :time-range="timeRange" @clear="viewer?.clear()" />
      <div v-else class="@container mx-2 flex items-center gap-1 md:ms-4 md:gap-2">
        <!-- The same row ContainerTitle draws for one copy, so the page keeps its shape. -->
        <div class="flex min-w-0 text-sm max-sm:flex-col max-sm:py-1.5 sm:items-center sm:gap-2">
          <div class="breadcrumbs ms-0 min-w-0 overflow-x-visible p-0 font-mono">
            <ul class="ps-0">
              <li v-if="hostLabel" class="font-thin max-md:hidden">{{ hostLabel }}</li>
              <li class="min-w-0">
                <div class="min-w-0">
                  <AppMenu :app>
                    <button
                      type="button"
                      class="btn btn-ghost btn-xs md:btn-sm relative flex max-w-full min-w-0 items-center gap-1.5 px-1.5 pointer-coarse:after:absolute pointer-coarse:after:inset-x-0 pointer-coarse:after:-top-2 pointer-coarse:after:bottom-0"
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
                      <mdi:chevron-down class="text-base-content/50 shrink-0" />
                    </button>
                  </AppMenu>
                </div>
              </li>
            </ul>
          </div>
          <div class="text-base-content/60 flex h-6 min-w-0 items-center gap-2 font-mono text-xs max-sm:ps-1.5">
            <!-- The log below is several put together. -->
            <span class="flex shrink-0 items-center gap-1.5 font-sans" data-testid="copies">
              <mdi:layers-triple-outline class="size-4" />
              {{ $t("label.container", app.copies.length) }}
            </span>
            <template v-if="about">
              <AppTrouble :status="about" :copies="app.copies" />
              <span v-if="about.version" class="flex min-w-0 items-center gap-1">
                <mdi:tag-outline class="size-3.5 shrink-0" />
                <bdi class="truncate" data-testid="version">{{ about.version }}</bdi>
              </span>
              <ContainerUpdateDot v-if="about.update" :container="about.update" />
            </template>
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
        <!-- On a phone the name needs the room more, as with one copy. -->
        <MultiContainerStat class="ms-auto max-sm:hidden" :containers="app.copies" />
        <LogFilterMenu v-if="!isMobile" />
        <FindButton class="max-sm:ms-auto" />
        <MultiContainerActionToolbar
          :name="app.group ? app.name : appFileName(app)"
          :pin="app.group ? undefined : app.copies[0]"
          :service
          :workload
          @clear="viewer?.clear()"
        />
      </div>
      <GoToTimeDialog />
      <LogVolumeStrip v-if="showLogVolume" />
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
import { appFileName, appStatus } from "@/models/appStatus";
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
const { hasUpdate, isDismissed } = useImageUpdates();
const about = computed(() => {
  if (app.group) return undefined;
  const copies = app.copies.toSorted((a, b) => a.created.getTime() - b.created.getTime());
  const versions = [...new Set(copies.map(runningVersion))];
  return {
    ...appStatus(app),
    // Two is an update under way.
    version: versions.length > 2 ? undefined : versions.join(" → "),
    update: updatesVisible() ? app.copies.find((c) => hasUpdate(c) && !isDismissed(c)) : undefined,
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

// Where the host does, the version is worth the room only during an update.
const tagged = computed(() => !byHost.value || new Set(app.copies.map(runningVersion)).size > 1);

const context = provideLoggingContext(
  toRef(() => app.copies),
  {
    showContainerName: !only.value && tagged.value,
    oneApp: toRef(() => !app.group),
    showHostname: byHost.value || (app.group?.hosts?.size ?? 0) > 1,
    timeRange: toRef(() => timeRange),
  },
);
Object.assign(context, page.filters);
onBeforeUnmount(() => (page.filters = { streamConfig: context.streamConfig, levels: context.levels }));
// The tags tell copies apart, so they come and go with the second copy. The menu can still flip it.
watch([() => !only.value, byHost, tagged], ([several, hosts, tagged], [, before]) => {
  context.showContainerName = several && tagged;
  if (hosts !== before) context.showHostname = hosts;
});
</script>
