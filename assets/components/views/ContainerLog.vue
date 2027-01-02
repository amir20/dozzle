<template>
  <ScrollableView :scrollable="scrollable" :owns-view-context="!closable" v-if="container">
    <template #header v-if="showTitle">
      <ContainerLogHeader
        :container="container"
        :closable="closable"
        :time-range="timeRange"
        @clear="viewer?.clear()"
        @close="emit('close')"
      />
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

const store = useContainerStore();
const container = store.currentContainer(toRef(() => id));
const visibleKeys = persistentVisibleKeysForContainer(container);
const viewer = useTemplateRef<ComponentExposed<typeof ViewerWithSource>>("viewer");

provideLoggingContext(
  toRef(() => [container.value]),
  { showContainerName: false, showHostname: false, timeRange: toRef(() => timeRange) },
);
</script>
