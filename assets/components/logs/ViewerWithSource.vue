<template>
  <EventSource ref="source" #default="{ messages }" :stream-source="streamSource" :entity="entity">
    <LogViewer :messages="decorate(messages)" :visible-keys="visibleKeys" />
  </EventSource>
</template>

<script lang="ts" setup generic="T">
import EventSource from "./EventSource.vue";
import { LogStreamSource } from "@/composable/logs/eventStreams";
import type { LogEntry, LogMessage } from "@/models/LogEntry";
import type { VisibleKeysSource } from "@/composable/logs/visible";
import { ComponentExposed } from "vue-component-type-helpers";

const {
  streamSource,
  visibleKeys,
  entity,
  decorate = (messages) => messages,
} = defineProps<{
  streamSource: (t: Ref<T>) => LogStreamSource;
  visibleKeys: VisibleKeysSource;
  entity: T;
  /** Adds rows of its own to the lines on their way to the screen. */
  decorate?: (messages: LogEntry<LogMessage>[]) => LogEntry<LogMessage>[];
}>();

const source = useTemplateRef<ComponentExposed<typeof EventSource>>("source");

defineExpose({
  clear: () => source.value?.clear(),
});

onKeyStroke(["l", "L"], (e) => {
  if ((e.ctrlKey || e.metaKey) && e.shiftKey) {
    source.value?.clear();
    e.preventDefault();
  }
});
</script>
