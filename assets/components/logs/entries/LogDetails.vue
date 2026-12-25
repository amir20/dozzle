<template>
  <!-- pe-24 keeps the title clear of the drawer's maximize/close buttons, which
       float over this slot. -->
  <header class="border-base-content/10 flex flex-wrap items-center gap-x-3 gap-y-2 border-b pe-24 pb-4">
    <span class="level-pill" :data-pill-level="entry.level ?? 'unknown'" v-if="entry.level">{{ entry.level }}</span>
    <h1 class="font-mono text-base tabular-nums max-md:hidden">
      <DateTime :date="entry.date" />
    </h1>
    <h2 class="text-base-content/55 text-xs">
      <RelativeTime :date="entry.date" />
      <span class="px-1">&middot;</span>
      <span :data-std="entry.std">{{ $t("log-details.on-std", { std: entry.std }) }}</span>
    </h2>
  </header>

  <div class="mt-5 flex flex-col gap-6">
    <!-- What the "New" chip on the line means, spelled out with what Cloud
         remembers about the pattern. Shown only when the chip is. -->
    <section v-if="memory" class="border-base-content/15 bg-base-200/40 flex flex-col gap-3 rounded-lg border p-4">
      <div class="flex items-center gap-2">
        <MemoryNewChip />
        <span class="font-semibold">{{ $t("log-details.memory-title") }}</span>
      </div>
      <p class="text-base-content/70 text-sm">{{ $t("log-details.memory-explain") }}</p>
      <div class="grid grid-cols-1 gap-x-6 gap-y-3 sm:grid-cols-3">
        <div class="min-w-0 sm:col-span-3">
          <div class="field-label">{{ $t("log-details.memory-pattern") }}</div>
          <div class="font-mono text-sm [overflow-wrap:anywhere]">{{ memory.pattern }}</div>
        </div>
        <div class="min-w-0">
          <div class="field-label">{{ $t("log-details.memory-first-seen") }}</div>
          <div class="font-medium">
            <template v-if="firstSeen">
              {{ firstSeenText }}
              <span class="text-base-content/55 text-xs font-normal">(<RelativeTime :date="firstSeen" />)</span>
            </template>
            <template v-else>{{ $t("log-details.memory-first-seen-now") }}</template>
          </div>
        </div>
        <div class="min-w-0">
          <div class="field-label">{{ $t("log-details.memory-last-hour") }}</div>
          <div class="font-medium">
            {{ $t("log-details.memory-lines", Math.round(memory.ratePerHour)) }}
          </div>
        </div>
      </div>
    </section>

    <!-- Facts about where the line came from. Small labels, plain values: this
         is context for the payload below, not the headline. -->
    <section class="grid grid-cols-1 gap-x-6 gap-y-3 sm:grid-cols-3">
      <div class="min-w-0">
        <div class="field-label">{{ $t("label.container-name") }}</div>
        <div class="truncate font-medium" :title="container?.name">{{ container?.name }}</div>
      </div>
      <div class="min-w-0">
        <div class="field-label">{{ $t("label.host") }}</div>
        <div class="truncate font-medium" :title="hostName">{{ hostName }}</div>
      </div>
      <div class="min-w-0">
        <div class="field-label">{{ $t("log-details.image") }}</div>
        <div class="truncate font-medium" :title="container?.image">
          {{ container?.image }}
          <span
            v-if="container?.imageVersion"
            class="text-base-content/50 font-normal"
            :title="
              $t('toolbar.image-version', { image: isolate(container.image), version: isolate(container.imageVersion) })
            "
            >({{ container.imageVersion }})</span
          >
        </div>
      </div>
    </section>

    <section class="flex flex-col gap-2">
      <div class="flex items-center gap-1">
        <div class="field-label">{{ $t("log-details.raw-json") }}</div>

        <button
          class="icon-btn swap ms-auto outline-hidden"
          @click="copy(entry.rawMessage, { quiet: true })"
          :class="{ 'hover:swap-active': copied }"
          :title="$t('log-details.copy')"
        >
          <mdi:check class="swap-on" />
          <mdi:content-copy class="swap-off" />
        </button>

        <button class="icon-btn outline-hidden" @click="downloadJSON()" :title="$t('log-details.download')">
          <mdi:download />
        </button>
      </div>
      <div dir="ltr" class="bg-base-200 border-base-content/10 max-h-125 overflow-auto rounded-md border p-3">
        <JsonFormatted :value="entry.rawMessage" class="text-xs leading-relaxed" />
      </div>
    </section>

    <section class="flex flex-col gap-2" v-if="entry instanceof ComplexLogEntry">
      <div class="flex items-center gap-3">
        <div class="field-label">{{ $t("log-details.fields") }}</div>
        <p class="text-base-content/45 text-xs">{{ $t("log-details.fields-hint") }}</p>
      </div>
      <!-- One neutral panel, like every other grouped surface. Values keep the Raw
           JSON colors above so a number reads as a number at a glance, and the
           chart action sits on the number it charts rather than in a column of
           identical icons at the far edge. -->
      <div class="border-base-content/15 bg-base-200/40 overflow-hidden rounded-lg border">
        <table class="w-full table-fixed border-collapse text-sm">
          <thead>
            <tr class="border-base-content/10 border-b">
              <th class="field-label py-2 ps-4 pe-3 text-start md:w-1/3">{{ $t("log-details.field") }}</th>
              <!-- The cell stays at every width so header and rows keep the same column
                   count; only the label goes, since the value beside it does too. -->
              <th class="field-label py-2 pe-3 text-start max-md:w-10">
                <span class="max-md:hidden">{{ $t("log-details.value") }}</span>
              </th>
              <th class="w-12 py-1 pe-2 text-end">
                <button
                  class="icon-btn text-base-content/50 hover:text-base-content outline-hidden"
                  :title="$t('log-details.toggle-all')"
                  @click="toggleAllFields = !toggleAllFields"
                >
                  <mdi:eye-outline class="size-4" v-if="toggleAllFields" />
                  <mdi:eye-off-outline class="size-4" v-else />
                </button>
              </th>
            </tr>
          </thead>
          <tbody ref="list">
            <tr
              v-for="{ key, value, enabled } in fields"
              :key="key.join('.')"
              class="field-row"
              :class="{ 'field-hidden': !enabled }"
            >
              <td class="relative cursor-move py-2 ps-4 pe-3 font-mono break-all">
                <mdi:drag-vertical class="drag-handle absolute start-0 top-1/2 size-4 -translate-y-1/2" />
                <span class="field-dim">{{ key.join(".") }}</span>
              </td>
              <td class="py-2 pe-3 font-mono">
                <div class="flex min-w-0 items-center gap-2">
                  <span
                    dir="auto"
                    class="field-dim min-w-0 truncate max-md:hidden rtl:text-right"
                    :title="JSON.stringify(value)"
                  >
                    <!-- A string is shown as the string it is: JsonFormatted would parse
                         "{\"id\":1}" into an object and disagree with the Raw JSON above. -->
                    <span v-if="typeof value === 'string'" class="text-green">{{ JSON.stringify(value) }}</span>
                    <JsonFormatted v-else :value="value" :block="false" />
                  </span>
                  <button
                    v-if="isChartable(value) && container"
                    class="chart-btn"
                    :title="$t('log-details.chart-field', { field: key.join('.') })"
                    @click="chartField(key, Number(value))"
                  >
                    <ph:chart-line-up class="size-3.5" />
                  </button>
                </div>
              </td>
              <td class="py-1 pe-2 text-end">
                <button
                  class="icon-btn outline-hidden"
                  :class="enabled ? 'text-base-content/60 hover:text-base-content' : 'text-base-content/30'"
                  :title="$t('log-details.toggle-field')"
                  @click="toggleField(key)"
                >
                  <mdi:eye-outline class="size-4" v-if="enabled" />
                  <mdi:eye-off-outline class="size-4" v-else />
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { ComplexLogEntry } from "@/models/LogEntry";
// Drawer-only, and it drags in apache-arrow; loading it eagerly put both on every log view.
const LogAnalytics = defineAsyncComponent(() => import("@/components/logs/LogAnalytics.vue"));
import { numericFieldQuery } from "@/utils/sql";
import { SHOWN_STATUSES } from "@/composable/cloud/patternMemory";

const { entry } = defineProps<{ entry: ComplexLogEntry }>();
const { copy, copied } = useCopy();
const { currentContainer } = useContainerStore();
const list = ref<HTMLElement>();
const container = currentContainer(toRef(() => entry.containerID));
const visibleKeys = persistentVisibleKeysForContainer(container);
const { hosts } = useHosts();
const hostName = computed(() => (container.value ? hosts.value[container.value.host]?.name : undefined));

const showDrawer = useDrawer();

const memory = computed(() =>
  entry.patternMemory && SHOWN_STATUSES.has(entry.patternMemory.status) ? entry.patternMemory : undefined,
);
const firstSeen = computed(() => (memory.value?.firstSeen ? new Date(memory.value.firstSeen / 1_000_000) : undefined));
const { locale } = useI18n();
const firstSeenText = computed(() =>
  firstSeen.value?.toLocaleString(locale.value, { dateStyle: "medium", timeStyle: "short" }),
);

const isChartable = (value: unknown) =>
  (typeof value === "number" || value instanceof Number) && Number.isFinite(Number(value));

function chartField(key: string[], value: number) {
  if (!container.value) return;
  showDrawer(LogAnalytics, { containers: [container.value], initialQuery: numericFieldQuery(key, value) }, "lg");
}

const { useSortable } = await import("@vueuse/integrations/useSortable");

function downloadJSON() {
  let content = entry.rawMessage;
  try {
    content = JSON.stringify(parseLogJson(content), null, 2);
  } catch {
    // not valid JSON, download as is
  }

  const name = (container.value?.name ?? "log").replace(/[^\w.-]+/g, "-");
  const timestamp = entry.date.toISOString().replace(/[:.]/g, "-");

  const url = URL.createObjectURL(new Blob([content], { type: "application/json" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = `${name}-${timestamp}.json`;
  link.click();
  URL.revokeObjectURL(url);
}

function toggleField(key: string[]) {
  if (visibleKeys.value.size === 0) {
    visibleKeys.value = new Map<string[], boolean>(fields.value.map(({ key }) => [key, true]));
  }

  const enabled = visibleKeys.value.get(key) ?? true;

  visibleKeys.value.set(key, !enabled);
}

const fields = computed({
  get() {
    const fieldsWithValue: { key: string[]; value: any; enabled: boolean }[] = [];
    const rawFields = parseLogJson(entry.rawMessage);
    const allFields = flattenJSONToMap(rawFields);
    if (visibleKeys.value.size === 0) {
      for (const [key, value] of allFields) {
        fieldsWithValue.push({ key, value, enabled: true });
      }
    } else {
      for (const [key, enabled] of visibleKeys.value) {
        const value = getDeep(rawFields, key);
        fieldsWithValue.push({ key, value, enabled });
      }

      for (const [key, value] of allFields) {
        if ([...visibleKeys.value.keys()].findIndex((k) => arrayEquals(k, key)) === -1) {
          fieldsWithValue.push({ key, value, enabled: true });
        }
      }
    }

    return fieldsWithValue;
  },
  set(value) {
    const map = new Map<string[], boolean>();
    for (const { key, enabled } of value) {
      map.set(key, enabled);
    }
    visibleKeys.value = map;
  },
});

const toggleAllFields = computed({
  get: () => fields.value.every(({ enabled }) => enabled),
  set(value) {
    if (visibleKeys.value.size === 0) {
      visibleKeys.value = new Map<string[], boolean>(fields.value.map(({ key }) => [key, true]));
    }
    for (const key of visibleKeys.value.keys()) {
      visibleKeys.value.set(key, value);
    }

    for (const field of fields.value) {
      visibleKeys.value.set(field.key, value);
    }
  },
});

useSortable(list, fields);
</script>

<style scoped>
@reference "@/main.css";

/* One label style for every section heading and column header, so the eye has
   a single "this is a label, not content" cue down the whole drawer. */
.field-label {
  @apply text-base-content/50 text-[0.7rem] font-semibold tracking-wider uppercase;
}

/* Keyed on data-pill-level, NOT data-level: LogLevel.vue ships an unscoped
   `[data-level="error"] { @apply !bg-red }` that would paint this solid and
   make the tint below unwinnable. */
.level-pill {
  background-color: color-mix(in oklab, var(--pill) 18%, transparent);
  color: var(--pill);
  border: 1px solid color-mix(in oklab, var(--pill) 40%, transparent);
  @apply inline-flex shrink-0 items-center rounded px-2 py-0.5 text-[0.7rem] font-bold tracking-wider uppercase;
  --pill: var(--color-base-content);
}
.level-pill[data-pill-level="debug"],
.level-pill[data-pill-level="trace"] {
  --pill: var(--color-purple);
}
.level-pill[data-pill-level="info"] {
  --pill: var(--color-green);
}
.level-pill[data-pill-level="warn"] {
  --pill: var(--color-orange);
}
.level-pill[data-pill-level="error"],
.level-pill[data-pill-level="fatal"] {
  --pill: var(--color-red);
}

[data-std="stdout"] {
  @apply text-blue;
}
[data-std="stderr"] {
  @apply text-red;
}

/* The handle only appears on the row being pointed at: eighteen of them stacked
   down the table read as noise, and the rows are draggable either way. */
.drag-handle {
  @apply text-base-content/40 opacity-0 transition-opacity;
}
.field-row {
  @apply border-base-content/10 border-b transition-colors last:border-b-0;
}
/* A field hidden from the stream stays listed so it can be turned back on,
   but reads as off: dimmed, not struck through. */
.field-hidden .field-dim {
  @apply opacity-35;
}
/* Quiet until the row is pointed at, then it lifts to primary: the one thing
   a numeric row offers beyond show/hide. */
.chart-btn {
  @apply text-base-content/35 hover:bg-primary/10 hover:text-primary shrink-0 rounded p-1 transition-colors;
}
.field-row:hover .chart-btn {
  @apply text-primary;
}
.field-row:hover {
  background-color: color-mix(in oklab, var(--color-base-content) 6%, transparent);
}
.field-row:hover .drag-handle {
  @apply opacity-100;
}
</style>
