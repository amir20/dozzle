<template>
  <div
    class="relative flex w-full items-start gap-x-2 group-[.compact]:items-stretch"
    @pointerenter.once="reached = true"
    @focusin.once="reached = true"
  >
    <LogActions :logEntry :container :menu="reached" />

    <LogStd :std="logEntry.std" class="shrink-0 select-none" v-if="showStd" />

    <!-- Without the room the tags stack under the timestamp, so they drop to the small
         size: a whole-size chip made every line two lines tall. -->
    <div
      class="flex gap-x-2 gap-y-0.5 group-[.compact]:gap-y-0 has-[>_*:nth-of-type(2)]:flex-col-reverse lg:mr-1 lg:flex-row! lg:gap-y-1"
    >
      <RandomColorTag
        class="w-30 shrink-0 select-none max-lg:text-xs max-lg:leading-4 lg:w-40"
        :value="host?.name ?? fullName"
        v-if="showHostname"
      />
      <RandomColorTag
        v-if="showContainerName"
        class="shrink-0 select-none group-[.compact]:flex-1 max-lg:text-xs max-lg:leading-4"
        :class="beforeVersion === '' ? 'w-20 lg:w-24' : 'w-30 lg:w-40'"
        :value="logEntry.containerID"
        :title="fullName"
        :truncateRight="beforeVersion === undefined"
      >
        {{ shortName }}
      </RandomColorTag>
      <LogDate v-if="showTimestamp" :date="logEntry.date" class="shrink-0 select-none" />
    </div>

    <slot />
  </div>
</template>
<script lang="ts" setup>
import { LogEntry } from "@/models/LogEntry";

const { logEntry } = defineProps<{
  logEntry: LogEntry<any>;
}>();
// The menu is most of a row's elements, so it is drawn once the row is pointed at, touched or focused.
const reached = ref(false);

const { showHostname, showContainerName, namePrefix, versioned } = useLoggingContext();

const { currentContainer, removedById } = useContainerStore();
const { hosts } = useHosts();

// A line can outlive its container: an update or recreate replaces it under a new
// id while the lines it already wrote stay on screen.
const container = currentContainer(toRef(() => logEntry.containerID));
const removed = removedById(toRef(() => logEntry.containerID));
const host = computed(() => hosts.value[(container.value ?? removed.value)?.host ?? ""]);
const fullName = computed(
  () => container.value?.name ?? (removed.value ? baseContainerName(removed.value.name) : logEntry.containerID),
);
const baseName = computed(() => baseContainerName(fullName.value));
const beforeVersion = computed(() => versioned.value.get(baseName.value));
// Only what tells its lines from the others': the name, the version, or both.
const shortName = computed(() => {
  if (beforeVersion.value !== undefined)
    return (
      beforeVersion.value + (container.value ? runningVersion(container.value) : tagOf(removed.value?.image ?? ""))
    );
  return baseName.value.startsWith(namePrefix.value) ? baseName.value.slice(namePrefix.value.length) : baseName.value;
});
</script>
