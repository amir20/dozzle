<template>
  <ScrollableView :scrollable="scrollable" :owns-view-context="!closable" v-if="container">
    <template #header v-if="showTitle">
      <div class="@container mx-2 flex items-center gap-1 md:ms-4 md:gap-2">
        <ContainerTitle :container="container" />
        <MultiContainerStat
          class="ms-auto lg:hidden lg:@3xl:flex"
          :containers="[container]"
          v-if="container.state === 'running'"
        />
        <!-- Stopped, the browser has nothing new to sample; Cloud has the run-up to the exit. -->
        <StoppedContainerStat
          v-else-if="cloudLinked && isStopped(container)"
          :key="container.id"
          class="ms-auto lg:hidden lg:@3xl:flex"
          :host="container.host"
          :id="container.id"
        />
        <!-- Unlinked, nothing outlives the run, so the strip's place says what would. -->
        <RouterLink
          v-else-if="canLinkCloud && !cloudLinked && isStopped(container)"
          to="/settings/cloud"
          class="link link-hover text-base-content/60 ms-auto flex min-w-0 items-center gap-1 text-xs lg:hidden lg:@3xl:flex"
          :title="$t('removed-container.stats-connect')"
          data-testid="stats-connect"
        >
          <mdi:cloud-outline class="text-info size-3.5 shrink-0" />
          <span class="truncate">{{ $t("removed-container.stats-connect") }}</span>
        </RouterLink>

        <!-- A phone or a pinned column has no room for the chip, so the toolbar's
             menu carries its rows instead. -->
        <LogFilterMenu v-if="!closable && !isMobile" :container="container" :range="timeRange" />
        <TimeRangeDialog v-if="!closable" />
        <ContainerActionsToolbar @clear="viewer?.clear()" :container="container" :filters="closable || isMobile" />
        <button
          type="button"
          class="btn btn-circle btn-xs"
          @click="close()"
          v-if="closable"
          :title="$t('toolbar.unpin')"
          :aria-label="$t('toolbar.unpin')"
        >
          <mdi:close />
        </button>
      </div>
    </template>
    <template #default>
      <ViewerWithSource
        ref="viewer"
        :stream-source="useContainerStream"
        :entity="container"
        :visible-keys="visibleKeys"
      />
    </template>
  </ScrollableView>
</template>

<script lang="ts" setup>
import ViewerWithSource from "@/components/logs/ViewerWithSource.vue";
import { ComponentExposed } from "vue-component-type-helpers";
import type { TimeRange } from "@/composable/logs/timeRange";
import { isStopped } from "@/models/Container";

const {
  id,
  showTitle = false,
  scrollable = false,
  closable = false,
  timeRange = { kind: "live" },
} = defineProps<{
  id: string;
  showTitle?: boolean;
  scrollable?: boolean;
  closable?: boolean;
  timeRange?: TimeRange;
}>();

const emit = defineEmits<{ close: [] }>();
const close = () => emit("close");

const store = useContainerStore();
const container = store.currentContainer(toRef(() => id));
const visibleKeys = persistentVisibleKeysForContainer(container);
const viewer = useTemplateRef<ComponentExposed<typeof ViewerWithSource>>("viewer");

provideLoggingContext(
  toRef(() => [container.value]),
  { showContainerName: false, showHostname: false, timeRange: toRef(() => timeRange) },
);

// Only someone who can link sees the hint; for everyone else it is not theirs to act on.
const { linked: cloudLinked, canLink: canLinkCloud } = useCloudSurface();
</script>
