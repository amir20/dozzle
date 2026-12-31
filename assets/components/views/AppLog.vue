<template>
  <ScrollableView :scrollable="scrollable">
    <template #header>
      <!-- One header or the other: going from one copy to two must not touch the log below. -->
      <ContainerLogHeader v-if="only" :container="only" :time-range="timeRange" @clear="viewer?.clear()" />
      <div v-else class="@container mx-2 flex items-center gap-1 md:ms-4 md:gap-2">
        <!-- The same row ContainerTitle draws for one copy, so the page keeps its shape. -->
        <div class="breadcrumbs ms-0 min-w-0 overflow-x-visible p-0 font-mono text-sm">
          <ul class="ps-0">
            <li v-if="hostLabel" class="font-thin max-md:hidden">{{ hostLabel }}</li>
            <li class="min-w-0">
              <div class="min-w-0">
                <AppMenu :app>
                  <button
                    type="button"
                    class="btn btn-ghost btn-xs md:btn-sm flex max-w-full min-w-0 items-center gap-1.5 px-1.5"
                  >
                    <octicon:container-24 class="size-4 shrink-0" />
                    <span class="truncate">{{ app.name }}</span>
                    <span class="text-base-content/50 text-xs tabular-nums">×{{ app.copies.length }}</span>
                    <mdi:chevron-down class="text-base-content/50 shrink-0" />
                  </button>
                </AppMenu>
              </div>
            </li>
          </ul>
        </div>
        <MultiContainerStat class="ms-auto" :containers="app.copies" />
        <LogFilterMenu v-if="!isMobile" />
        <MultiContainerActionToolbar :name="app.name" @clear="viewer?.clear()" />
      </div>
      <GoToTimeDialog />
      <LogVolumeStrip v-if="showLogVolume && fitsVolumeStrip" :app />
    </template>
    <template #default>
      <ViewerWithSource
        ref="viewer"
        :stream-source="useAppStream"
        :entity="app"
        :visible-keys="visibleKeys"
        :decorate="(messages) => markReplaced(messages, app, past)"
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
import { appPageKey } from "@/composable/logs/appPage";
import { usePastContainers } from "@/composable/containers/pastContainers";
import { markReplaced } from "@/composable/logs/replacedContainers";
import { visibleKeysForContainer } from "@/composable/app/storage";

const {
  app,
  scrollable = false,
  timeRange = { kind: "live" },
} = defineProps<{ app: App; scrollable?: boolean; timeRange?: TimeRange }>();

const { past } = usePastContainers(toRef(() => app));
const viewer = useTemplateRef<ComponentExposed<typeof ViewerWithSource>>("viewer");
const only = computed(() => (app.copies.length === 1 ? app.copies[0] : undefined));

// Several hosts means the name alone does not say where this runs, as in ContainerTitle.
const hostLabel = computed(() => {
  const labels = new Set(app.copies.map((c) => c.hostLabel));
  return config.hosts.length > 1 && labels.size === 1 ? [...labels][0] : undefined;
});

// With one copy its fields apply to every line, so those of the copy it replaced keep theirs.
const byContainer = useVisibleKeysByContainer();
const visibleKeys = computed(() => (only.value ? visibleKeysForContainer(only.value) : byContainer));

const context = provideLoggingContext(
  toRef(() => app.copies),
  { showContainerName: !only.value, timeRange: toRef(() => timeRange) },
);
const page = inject(appPageKey)!;
Object.assign(context, page.filters);
onBeforeUnmount(() => (page.filters = { streamConfig: context.streamConfig, levels: context.levels }));
// Names tell copies apart, so they come and go with the second copy. The menu can still flip it.
watch(only, (now, before) => {
  if (!now !== !before) context.showContainerName = !now;
});
</script>
