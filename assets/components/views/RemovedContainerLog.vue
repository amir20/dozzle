<template>
  <ScrollableView :scrollable="scrollable">
    <!-- Unnamed until the local record or Cloud's first line says what it was. -->
    <template #header v-if="removed || firstHit">
      <div class="mx-2 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 md:ml-4">
        <span v-if="hostName" class="font-mono text-sm font-thin max-md:hidden">{{ hostName }} /</span>
        <span class="truncate font-mono text-sm" data-testid="removed-name">{{ name }}</span>
        <span class="status-pill status-pill-neutral shrink-0">{{ $t("removed-container.pill") }}</span>
        <mdi:cloud-outline v-if="cloud" class="size-4 shrink-0 opacity-60" :title="$t('removed-container.in-cloud')" />
        <span class="text-base-content/60 flex min-w-0 items-center gap-1.5 text-xs">
          <span v-if="removed?.image" class="truncate font-mono max-sm:hidden">{{ removed.image }}</span>
          <template v-if="exitText">
            <span class="text-base-content/40">·</span>
            <span class="font-mono whitespace-nowrap">{{ exitText }}</span>
          </template>
          <template v-if="removedAt">
            <span class="text-base-content/40">·</span>
            <span class="whitespace-nowrap" :title="removedAt.toLocaleString()">
              {{ $t(atKey, { time: removedAgo }) }}
            </span>
          </template>
        </span>
      </div>
      <p v-if="cloud" class="text-base-content/60 mx-2 mt-1 text-xs md:ml-4" data-testid="removed-banner">
        {{ $t("removed-container.banner") }}
      </p>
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
const { hosts } = useHosts();
const route = useRoute();
const logs = useRemovedContainerLogs(toRef(() => id));

const minLevelDocs = "https://dozzle.dev/guide/dozzle-cloud/your-data#dev-dozzle-cloud-min-level";

// The local record names it when there is one; otherwise the lines Cloud kept do.
const firstHit = computed(() => logs.hits.value.at(-1));
const name = computed(() => removed?.name || firstHit.value?.containerName || id);
const host = computed(() => removed?.host || firstHit.value?.hostId || "");
const hostName = computed(() => (config.hosts.length > 1 ? (hosts.value[host.value]?.name ?? host.value) : ""));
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
