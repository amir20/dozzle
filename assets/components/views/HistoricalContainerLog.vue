<template>
  <ScrollableView :scrollable="scrollable" v-if="container">
    <template #header v-if="showTitle">
      <div class="@container mx-2 flex items-center gap-2 md:ms-4">
        <ContainerTitle :container="container" historical />

        <div class="ms-auto flex items-center gap-1">
          <button
            type="button"
            class="btn btn-square btn-ghost btn-xs"
            :title="$t('time-range.shift-earlier')"
            :aria-label="$t('time-range.shift-earlier')"
            @click="shift(-1)"
          >
            <mdi:chevron-left class="rtl:-scale-x-100" />
          </button>
          <!-- The toolbar is hidden on a phone here, so the chip stays. -->
          <LogFilterMenu :container="container" :range="timeRange" />
          <TimeRangeDialog />
          <button
            type="button"
            class="btn btn-square btn-ghost btn-xs"
            :title="$t('time-range.shift-later')"
            :aria-label="$t('time-range.shift-later')"
            @click="shift(1)"
          >
            <mdi:chevron-right class="rtl:-scale-x-100" />
          </button>
        </div>

        <router-link
          :to="{ name: '/container/[id]', params: { id: container.id } }"
          class="btn btn-secondary btn-sm shrink-0"
          :title="$t('tooltip.live-logs')"
          v-if="container.state === 'running'"
        >
          <mdi:lightning-bolt />
          {{ $t("button.live-logs") }}
        </router-link>

        <ContainerActionsToolbar class="max-md:hidden" :container="container" historical />
        <a class="btn btn-circle btn-xs" @click="close()" v-if="closable">
          <mdi:close />
        </a>
      </div>
      <!-- Where the lines in the range sit against what came before and after, and
           a drag across it is the quickest way to narrow in on an incident. -->
      <LogVolumeChart
        v-if="!volumeUnsupported && !(volume && isEmptyHistogram(volume))"
        class="mx-2 mt-2 md:mx-4"
        height-class="h-8"
        :data="volume"
        :selection="{ from: date, to: until }"
        selectable
        @select="selectRange"
      />
    </template>
    <template #default>
      <ViewerWithSource
        ref="viewer"
        :stream-source="useHistoricalContainerLog"
        :entity="historicalContainer"
        :visible-keys="visibleKeys"
      />
    </template>
  </ScrollableView>
</template>

<script lang="ts" setup>
import ViewerWithSource from "@/components/logs/ViewerWithSource.vue";
import { HistoricalContainer } from "@/models/Container";
import { ComponentExposed } from "vue-component-type-helpers";
import { timeRangeRoute, type TimeRange } from "@/composable/logs/timeRange";
import { isEmptyHistogram } from "@/composable/logs/logHistogram";

const {
  id,
  showTitle = false,
  scrollable = false,
  closable = false,
  date,
  until,
} = defineProps<{
  id: string;
  showTitle?: boolean;
  scrollable?: boolean;
  closable?: boolean;
  date: Date;
  until: Date;
}>();

const emit = defineEmits<{ close: [] }>();
const close = () => emit("close");

const store = useContainerStore();
const container = store.currentContainer(toRef(() => id));
const historicalContainer = toRef(() => new HistoricalContainer(container.value, date, until));
const timeRange = computed<TimeRange>(() => ({ kind: "range", from: date, until }));

const router = useRouter();
function selectRange(from: Date, to: Date) {
  router.replace(timeRangeRoute(id, { kind: "range", from, until: to }));
}
// ‹ › move the window by its own length, the way a pager turns a page.
function shift(direction: -1 | 1) {
  const span = (until.getTime() - date.getTime()) * direction;
  selectRange(new Date(date.getTime() + span), new Date(until.getTime() + span));
}

// The chart shows the range with as much again on each side, up to now.
const volumeWindow = computed(() => {
  const span = until.getTime() - date.getTime();
  return {
    from: new Date(date.getTime() - span),
    to: new Date(Math.min(Date.now(), until.getTime() + span)),
  };
});
const { data: volume, unsupported: volumeUnsupported } = useLogHistogram(
  toRef(() => container.value!),
  volumeWindow,
  90,
);
const visibleKeys = persistentVisibleKeysForContainer(container);

useTemplateRef<ComponentExposed<typeof ViewerWithSource>>("viewer");

provideLoggingContext(
  toRef(() => [container.value]),
  { showContainerName: false, showHostname: false, historical: true, timeRange },
);
</script>
