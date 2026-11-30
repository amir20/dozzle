<template>
  <ScrollableView :scrollable="scrollable">
    <!-- Unnamed until the local record or Cloud's first line says what it was. -->
    <template #header v-if="removed || firstHit">
      <!-- The live view's title row, so a removed container reads like any other one;
           what is gone (state, live actions) is said by the pill and the menu instead. -->
      <div class="@container mx-2 flex min-w-0 items-center gap-1 md:ml-4 md:gap-2">
        <ContainerTitle :container="containers[0]" :pinnable="false" />
        <span class="status-pill status-pill-neutral shrink-0">{{ $t("removed-container.pill") }}</span>
        <span class="text-base-content/60 flex min-w-0 shrink items-center gap-1.5 text-xs">
          <template v-if="exitText">
            <span class="font-mono whitespace-nowrap">{{ exitText }}</span>
            <span v-if="removedAt" class="text-base-content/40">·</span>
          </template>
          <span v-if="removedAt" class="truncate" :title="removedAt.toLocaleString()">
            {{ $t(atKey, { time: removedAgo }) }}
          </span>
        </span>
        <span
          v-if="cloud"
          class="text-base-content/50 ml-auto hidden shrink-0 items-center gap-1 text-xs @3xl:inline-flex"
          data-testid="removed-banner"
        >
          <mdi:cloud-outline class="size-3.5" />{{ $t("removed-container.banner") }}
        </span>
        <Popover v-if="cloud" hover sheet placement="bottom-end" panel-class="log-menu-panel" class="ml-auto @3xl:ml-0">
          <template #trigger>
            <button type="button" class="icon-btn btn btn-ghost btn-sm w-8 px-0" data-testid="removed-actions">
              <mdi:dots-vertical class="size-4" />
            </button>
          </template>
          <ul class="menu log-menu w-full p-0">
            <li class="section">{{ $t("toolbar.section-export") }}</li>
            <li v-if="config.enableDownload">
              <a @click="downloadLogs()"><octicon:download-24 /> {{ $t("toolbar.download") }}</a>
            </li>
            <li>
              <a @click="copyLogs()"><mdi:content-copy /> {{ $t("toolbar.copy-logs") }}</a>
            </li>
            <li>
              <a @click="copy(permalink)"><material-symbols:link /> {{ $t("toolbar.copy-permalink") }}</a>
            </li>
          </ul>
        </Popover>
      </div>
    </template>

    <div v-if="!cloud" class="text-base-content/60 p-4 text-sm" data-testid="removed-local">
      <p>{{ $t("removed-container.local-only", { name, time: removedAgo }) }}</p>
      <p class="mt-1">
        {{ $t("removed-container.cloud-keeps") }}
        <router-link to="/settings/cloud" class="link">{{ $t("cloud-search.cta-settings") }}</router-link>
      </p>
    </div>

    <div v-else-if="logs.loading.value" class="text-base-content/60 flex items-center gap-2 p-4 text-xs">
      <span class="loading loading-spinner loading-xs"></span>
    </div>

    <div v-else-if="logs.error.value" class="text-base-content/60 flex items-center gap-3 p-4 text-sm">
      <span>{{ $t("removed-container.load-failed") }}</span>
      <button type="button" class="btn btn-sm" @click="load()">{{ $t("button.retry") }}</button>
    </div>

    <div v-else-if="logs.messages.value.length === 0" class="p-4" data-testid="removed-empty">
      <InlineNotice type="info">
        {{ $t("removed-container.no-logs") }}
        <a :href="minLevelDocs" target="_blank" rel="noopener" class="link">{{
          $t("removed-container.no-logs-docs")
        }}</a>
      </InlineNotice>
    </div>

    <template v-else>
      <div
        ref="top"
        class="text-base-content/40 flex h-10 items-center justify-center text-xs"
        data-testid="removed-top"
      >
        <span v-if="logs.loadingMore.value" class="loading loading-spinner loading-xs"></span>
        <span v-else-if="logs.olderFailed.value" class="flex items-center gap-2" data-testid="removed-older-failed">
          {{ $t("removed-container.load-failed") }}
          <button type="button" class="btn btn-xs" @click="loadOlder()">{{ $t("button.retry") }}</button>
        </span>
        <span v-else-if="logs.hasMore.value"></span>
        <span v-else-if="logs.startReached.value">{{ $t("removed-container.start-of-logs") }}</span>
        <span v-else>{{ $t("removed-container.past-retention") }}</span>
      </div>
      <div ref="list">
        <LogList :messages="logs.messages.value" />
      </div>
      <div
        ref="end"
        class="text-base-content/40 border-base-content/10 mx-4 mt-2 mb-4 border-t pt-2 text-center font-mono text-xs"
        data-testid="removed-end"
      >
        {{ endMarker }}
      </div>
    </template>
  </ScrollableView>
</template>

<script lang="ts" setup>
import { Container } from "@/models/Container";
import type { RemovedContainer } from "@/types/generated/container";
import { useRemovedContainerLogs } from "@/composable/cloud/removedContainerLogs";

const {
  id,
  removed,
  cloud,
  date,
  scrollable = false,
} = defineProps<{
  id: string;
  /** What this Dozzle remembers of the container, when it saw it go. */
  removed?: RemovedContainer;
  /** Dozzle Cloud can be asked for the lines. */
  cloud: boolean;
  /** A deep link's moment, which opens centred instead of at the bottom. */
  date?: Date;
  scrollable?: boolean;
}>();

const emit = defineEmits<{ loaded: [found: boolean] }>();

const { t } = useI18n();
const route = useRoute();
const logs = useRemovedContainerLogs(toRef(() => id));

const minLevelDocs = "https://dozzle.dev/guide/dozzle-cloud/your-data#dev-dozzle-cloud-min-level";

// The local record names it when there is one; otherwise the lines Cloud kept do.
const firstHit = computed(() => logs.hits.value.at(-1));
const name = computed(() => removed?.name || firstHit.value?.containerName || id);
const host = computed(() => removed?.host || firstHit.value?.hostId || "");
const removedAt = computed(() => (removed ? new Date(removed.removedAt) : undefined));
// Read back from Cloud after a restart, the time is only the newest stored line.
const atKey = computed(() => (removed?.fromCloud ? "removed-container.last-log" : "removed-container.removed-at"));
const removedAgo = computed(() => {
  relativeTimeTick.value;
  return removedAt.value ? toRelativeTime(removedAt.value, locale.value === "" ? undefined : locale.value) : "";
});
const exitText = computed(() => {
  if (removed?.oomKilled) return t("removed-container.oom");
  if (removed?.exitCode !== undefined) return t("removed-container.exit", { code: removed.exitCode });
  return "";
});

// "Container stopped · exit 137 · removed 14:02", with only the parts that are known.
const endMarker = computed(() => {
  const parts = [t("removed-container.stopped")];
  if (exitText.value) parts.push(exitText.value);
  if (removedAt.value) {
    const clock = removedAt.value.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
    parts.push(t(atKey.value, { time: clock }));
  }
  return parts.join(" · ");
});

const { copy, copyLazy } = useCopy();
// The page's own URL: a removed container keeps the address it had.
const permalink = computed(() => new URL(route.fullPath, window.location.origin).href);
// Dozzle no longer has the container, so both read Cloud's stored lines instead of the server.
const copyLogs = () => copyLazy(() => logs.exportText());
async function downloadLogs() {
  const blob = new Blob([await logs.exportText()], { type: "text/plain" });
  const a = Object.assign(document.createElement("a"), {
    href: URL.createObjectURL(blob),
    download: `${name.value}.log`,
  });
  a.click();
  URL.revokeObjectURL(a.href);
}

// The entry components read the view's container off the logging context.
const containers = computed(() => [
  new Container({
    id,
    name: name.value,
    host: host.value,
    image: removed?.image ?? "",
    command: "",
    created: new Date(0),
    startedAt: firstHit.value ? new Date(logs.hits.value[0].ts / 1e6) : new Date(0),
    finishedAt: removed ? new Date(removed.finishedAt) : new Date(0),
    state: "deleted",
    cpuLimit: 0,
    memoryLimit: 0,
  }),
]);
provideLoggingContext(containers, { historical: true });

const top = useTemplateRef<HTMLElement>("top");
const list = useTemplateRef<HTMLElement>("list");
const end = useTemplateRef<HTMLElement>("end");

// The line a deep link names: its logId when the link has one, else the last line
// at or before the moment.
function targetRow(): HTMLElement | undefined {
  const rows = [...(list.value?.querySelectorAll<HTMLElement>("li[data-time]") ?? [])];
  const logId = typeof route.query.logId === "string" ? route.query.logId : "";
  if (logId) {
    const exact = rows.find((row) => row.id === logId);
    if (exact) return exact;
  }
  if (!date) return undefined;
  return rows.filter((row) => Number(row.dataset.time) <= date.getTime()).at(-1) ?? rows[0];
}

async function load() {
  await logs.load(date?.getTime());
  // Only an answer counts: a failed load says nothing about whether Cloud knows it.
  if (logs.loaded.value) emit("loaded", logs.hits.value.length > 0);
  if (!cloud) return;
  await nextTick();
  const row = date ? targetRow() : undefined;
  if (row) {
    row.classList.add("log-permalink-target");
    row.scrollIntoView({ block: "center" });
  } else {
    end.value?.scrollIntoView({ block: "end" });
  }
}

// Scrolling up to the top loads the page before it, keeping the line that was on top in place.
// A failed page waits for the retry button rather than refiring on every scroll.
async function loadOlder() {
  const anchor = list.value?.querySelector<HTMLElement>("li[data-time]");
  await logs.loadOlder();
  await nextTick();
  anchor?.scrollIntoView({ block: "start" });
}

useIntersectionObserver(top, ([entry]) => {
  if (!entry?.isIntersecting || !logs.hasMore.value || logs.loadingMore.value || logs.olderFailed.value) return;
  loadOlder();
});

onMounted(() => {
  if (cloud) load();
});
</script>
