<template>
  <ScrollableView :scrollable="scrollable">
    <template #header>
      <!-- One header or the other: going from one copy to two must not touch the log below. -->
      <ContainerLogHeader v-if="only" :container="only" :time-range="timeRange" @clear="viewer?.clear()" />
      <div v-else class="@container mx-2 flex items-center gap-1 md:ms-4 md:gap-2">
        <octicon:container-24 />
        <span v-if="hostLabel" class="font-mono text-sm font-thin max-md:hidden">{{ hostLabel }} ›</span>
        <AppMenu :app>
          <button type="button" class="btn btn-ghost btn-xs md:btn-sm">
            <span class="font-mono">{{ app.name }}</span>
            <span class="badge badge-xs badge-neutral">{{ app.copies.length }}</span>
            <mdi:chevron-down class="text-base-content/50" />
          </button>
        </AppMenu>
        <MultiContainerStat class="ms-auto" :containers="app.copies" />
        <LogFilterMenu v-if="!isMobile" />
        <MultiContainerActionToolbar :name="app.name" @clear="viewer?.clear()" />
      </div>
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
import type { TimeRange } from "@/composable/logs/timeRange";
import type { App } from "@/models/appKey";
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
// Names tell copies apart, so they come and go with the second copy. The menu can still flip it.
watch(only, (now, before) => {
  if (!now !== !before) context.showContainerName = !now;
});
</script>
