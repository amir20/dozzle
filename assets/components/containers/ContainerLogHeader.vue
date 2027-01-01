<template>
  <div class="@container mx-2 flex items-center gap-1 md:ms-4 md:gap-2">
    <ContainerTitle :container="container" />
    <LastVisitJump />
    <MultiContainerStat
      class="ms-auto hidden max-lg:@xl:flex lg:@3xl:flex"
      :containers="[container]"
      v-if="container.state === 'running'"
    />
    <!-- Stopped, the browser has nothing new to sample; Cloud has the run-up to the exit. -->
    <StoppedContainerStat
      v-else-if="cloudLinked && isStopped(container)"
      :key="container.id"
      class="ms-auto max-sm:hidden lg:hidden lg:@3xl:flex"
      :host="container.host"
      :id="container.id"
    />

    <!-- A phone or a pinned column has no room for the chip, so the toolbar's
         menu carries its rows instead. -->
    <LogFilterMenu v-if="!closable && !isMobile" :container="container" :range="timeRange" :anchor />
    <TimeRangeDialog v-if="!closable" />
    <FindButton v-if="!closable" class="max-sm:ms-auto" />
    <ContainerActionsToolbar
      :class="{ 'max-sm:ms-auto': closable }"
      @clear="emit('clear')"
      :container="container"
      :filters="closable || isMobile"
    />
    <button
      type="button"
      class="btn btn-circle btn-xs"
      @click="emit('close')"
      v-if="closable"
      :title="$t('toolbar.unpin')"
      :aria-label="$t('toolbar.unpin')"
    >
      <mdi:close />
    </button>
  </div>
</template>

<script lang="ts" setup>
import { momentOf, type TimeRange } from "@/composable/logs/timeRange";
import { type Container, isStopped } from "@/models/Container";

const { closable = false, timeRange } = defineProps<{
  container: Container;
  closable?: boolean;
  timeRange: TimeRange;
}>();
const emit = defineEmits<{ clear: []; close: [] }>();

const { caughtUp } = useLoggingContext();
const anchor = computed(() => (caughtUp.value ? undefined : momentOf(timeRange)));

const { linked: cloudLinked } = useCloudSurface();
</script>
