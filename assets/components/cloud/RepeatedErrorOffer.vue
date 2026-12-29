<template>
  <div class="text-base-content/60 flex flex-wrap items-center gap-x-3 font-sans text-sm" data-testid="repeated-error">
    <span>{{ $t("cloud.ask.repeat-count", { count: error.count }) }}</span>
    <button v-if="config.enableNotifications" type="button" class="offer" data-testid="repeat-alert" @click="alertMe">
      <mdi:bell-outline class="size-4 shrink-0" />
      {{ $t("cloud.ask.repeat-alert") }}
    </button>
    <button type="button" class="offer" data-testid="repeat-cause" @click="showCause">
      <mdi:cloud-outline class="text-info size-4 shrink-0" />
      {{ $t("cloud.ask.repeat-link") }}
    </button>
    <button
      type="button"
      class="btn btn-ghost btn-xs btn-square -ms-1.5 opacity-60"
      :aria-label="$t('cloud.ask.repeat-hide')"
      :title="$t('cloud.ask.repeat-hide')"
      @click="$emit('hide')"
    >
      <mdi:close class="size-3.5" />
    </button>
  </div>
</template>

<script lang="ts" setup>
import type { LogEntry, LogMessage, JSONObject } from "@/models/LogEntry";
import { errorKey, type RepeatedError } from "@/composable/logs/repeatedError";
import { alertForError } from "@/composable/notifications/alertForm";
// Both only ever open in the drawer, so they load when it does.
const AlertForm = defineAsyncComponent(() => import("@/components/notifications/AlertForm.vue"));
const RepeatedErrorPanel = defineAsyncComponent(() => import("./RepeatedErrorPanel.vue"));

const { error, messages } = defineProps<{ error: RepeatedError; messages: LogEntry<LogMessage>[] }>();
defineEmits<{ hide: [] }>();

const showDrawer = useDrawer();
const { currentContainer } = useContainerStore();
const container = currentContainer(toRef(() => error.line.containerID));

function alertMe() {
  if (!container.value) return;
  trackUsage("cloud.offer.repeat.alert");
  const prefill = alertForError(container.value, error.line as LogEntry<string | JSONObject>);
  showDrawer(AlertForm, { prefill }, "lg");
}

function showCause() {
  if (!container.value) return;
  trackUsage("cloud.offer.repeat.cause");
  const lines = messages.filter((line) => errorKey(line) === error.key);
  showDrawer(RepeatedErrorPanel, { container: container.value, lines }, "md");
}
</script>

<style scoped>
@reference "@/main.css";
.offer {
  @apply link link-hover text-base-content flex items-center gap-1 whitespace-nowrap;
}
</style>
