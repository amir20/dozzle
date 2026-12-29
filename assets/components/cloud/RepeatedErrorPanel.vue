<template>
  <div class="flex flex-col gap-6 p-4" data-testid="repeated-error-panel">
    <div>
      <div class="text-base-content/60 pe-16 text-sm">{{ container.name }}</div>
      <h2 class="mt-2 line-clamp-4 font-mono text-lg font-semibold wrap-anywhere">{{ says }}</h2>
      <p class="text-base-content/60 mt-1 text-sm">{{ $t("cloud.ask.repeat-count", { count: lines.length }) }}</p>
      <div class="relative mt-4 h-6" aria-hidden="true">
        <i
          v-for="line in lines"
          :key="line.id"
          class="bg-error absolute inset-y-0 w-0.5 rounded-full"
          :style="{ insetInlineStart: `${position(line.date)}%` }"
        ></i>
      </div>
      <div class="text-base-content/50 mt-1 flex justify-between text-xs">
        <DateTime :date="first.date" />
        <DateTime :date="last.date" />
      </div>
    </div>

    <div class="border-base-content/10 border-t pt-6">
      <h3 class="flex items-center gap-2 text-lg font-semibold">
        <mdi:cloud-outline class="text-info size-5 shrink-0" />
        {{ $t("cloud.ask.panel-title") }}
      </h3>
      <ul class="text-base-content/80 mt-4 space-y-3 text-sm">
        <li class="flex items-start gap-3">
          <mdi:magnify class="text-info mt-0.5 size-4 shrink-0" />
          {{ $t("cloud.ask.panel-cause") }}
        </li>
        <li class="flex items-start gap-3">
          <mdi:bell-ring-outline class="text-info mt-0.5 size-4 shrink-0" />
          {{ $t("cloud.ask.panel-alerts") }}
        </li>
        <li class="flex items-start gap-3">
          <mdi:lightbulb-on-outline class="text-info mt-0.5 size-4 shrink-0" />
          {{ $t("cloud.ask.panel-watch") }}
        </li>
      </ul>
      <button type="button" class="btn btn-primary mt-6 w-full" :disabled="isLinking" @click="findCause">
        <span v-if="isLinking" class="loading loading-spinner loading-sm"></span>
        {{ $t("cloud.ask.repeat-link") }}
      </button>
      <InlineNotice v-if="failed" type="error" class="mt-3">{{ $t("error.something-went-wrong") }}</InlineNotice>
      <p class="text-base-content/60 mt-3 text-center text-xs">{{ $t("cloud.ask.panel-note") }}</p>
    </div>
  </div>
</template>

<script lang="ts" setup>
import type { Container } from "@/models/Container";
import { ComplexLogEntry, type LogEntry, type LogMessage } from "@/models/LogEntry";
import { messageKeyOf } from "@/composable/logs/similarSearch";
import { toViewLogLine } from "@/composable/logs/viewContext";

const { container, lines } = defineProps<{
  container: Container;
  /** Every time the error came up, oldest first. */
  lines: LogEntry<LogMessage>[];
}>();

const { t } = useI18n();
const first = computed(() => lines[0]);
const last = computed(() => lines[lines.length - 1]);

const says = computed(() => {
  const entry = last.value;
  const key = entry instanceof ComplexLogEntry && messageKeyOf(entry.unfilteredMessage);
  return key ? htmlToText(String((entry as ComplexLogEntry).unfilteredMessage[key])) : toViewLogLine(entry).message;
});

// Up to 99%, so the last mark stays inside.
const position = (date: Date) => {
  const span = last.value.date.getTime() - first.value.date.getTime();
  return span ? ((date.getTime() - first.value.date.getTime()) / span) * 99 : 0;
};

const isLinking = ref(false);
const failed = ref(false);
async function findCause() {
  isLinking.value = true;
  failed.value = false;
  try {
    await linkToAsk("log", { container, question: t("cloud.ask.repeat-question"), line: toViewLogLine(last.value) });
  } catch {
    failed.value = true;
    isLinking.value = false;
  }
}
</script>
