<template>
  <div ref="root" class="flex min-h-full flex-col">
    <div class="space-y-6 p-4 pb-8">
      <div class="pe-20">
        <h2 class="text-2xl font-bold">{{ $t("updates.title") }}</h2>
        <p class="text-base-content/60">
          {{ showingJob ? $t("updates.subtitle-running") : $t("updates.subtitle") }}
        </p>
      </div>

      <InlineNotice v-if="job?.running && job.trigger === 'schedule'" type="info">
        {{ $t("updates.scheduled-running") }}
      </InlineNotice>

      <!-- The job's own list once one is underway: its containers are being
           recreated under new ids, so the store no longer knows them by the
           ids this drawer was opened with. -->
      <div
        v-if="showingJob && job"
        class="border-base-content/15 bg-base-200/40 divide-base-content/10 divide-y rounded-lg border"
      >
        <div v-for="item in job.items" :key="`${item.host}/${item.id}`" class="flex items-start gap-3 p-4">
          <div class="mt-0.5 flex size-7 shrink-0 items-center justify-center rounded-full" :class="tint(item)">
            <span
              v-if="!isFinished(item.status) && item.status !== 'queued'"
              class="loading loading-spinner size-3.5"
            ></span>
            <mdi:check v-else-if="item.status === 'done' || item.status === 'up-to-date'" class="size-4" />
            <mdi:alert-circle-outline v-else-if="item.status === 'error'" class="size-4" />
            <mdi:restore v-else-if="item.status === 'rolled-back'" class="size-4" />
            <mdi:clock-outline v-else class="size-4" />
          </div>
          <div class="min-w-0 flex-1">
            <div class="truncate text-sm font-medium">{{ item.name }}</div>
            <div class="text-base-content/60 truncate font-mono text-xs">
              {{ item.image }}
              <template v-if="multipleHosts">
                <span class="text-base-content/40"> · {{ hosts[item.host]?.name ?? item.host }}</span>
              </template>
            </div>
            <div v-if="item.error" class="text-base-content/60 mt-1 text-xs wrap-anywhere">
              {{ updateErrorText(item.error, $t) }}
            </div>
          </div>
          <span class="status-pill shrink-0" :class="pill(item.status)">
            {{ $t(`updates.status.${item.status}`) }}
            <template v-if="item.status === 'pulling' && item.total">
              {{ Math.round(((item.current ?? 0) / item.total) * 100) }}%
            </template>
          </span>
        </div>
      </div>

      <template v-else>
        <div
          v-if="candidates.length"
          class="border-base-content/15 bg-base-200/40 divide-base-content/10 divide-y rounded-lg border"
        >
          <label
            v-for="container in candidates"
            :key="container.id"
            :ref="(el) => container.id === focus && (focusEl = el as HTMLElement)"
            class="hover:bg-base-300/40 flex items-start gap-3 p-4 transition-colors"
          >
            <!-- A stopped container is listed, since its update is waiting, but
                 never updated: it has to be started first. One labelled check is
                 updated outside Dozzle. -->
            <input
              v-if="config.enableUpdates"
              v-model="selected"
              type="checkbox"
              class="checkbox checkbox-sm mt-0.5"
              :value="container.id"
              :disabled="!selectable(container)"
            />
            <ContainerIcon :state="container.state" :health="container.health" :slug="container.icon" class="size-6" />
            <div class="min-w-0 flex-1">
              <div class="truncate text-sm font-medium">{{ container.name }}</div>
              <div class="text-base-content/60 truncate font-mono text-xs">
                {{ container.image }}
                <template v-if="multipleHosts">
                  <span class="text-base-content/40"> · {{ container.hostLabel }}</span>
                </template>
              </div>
              <div class="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs">
                <ImageUpdateVersions :result="resultFor(container)" />
                <template v-if="container.releaseNotesUrl">
                  <span
                    v-if="resultFor(container)?.latestVersion || resultFor(container)?.versionReason"
                    class="text-base-content/40"
                    >·</span
                  >
                  <a
                    :href="container.releaseNotesUrl"
                    target="_blank"
                    rel="noreferrer noopener"
                    class="text-base-content/60 hover:text-base-content inline-flex items-center gap-1 transition-colors"
                  >
                    {{ $t("updates.release-notes") }}
                    <mdi:open-in-new class="size-3 opacity-40" />
                  </a>
                </template>
              </div>
              <div v-if="checkOnly(container)" class="text-base-content/60 mt-1 text-xs">
                <i18n-t scope="global" keypath="updates.check-only">
                  <template #label>
                    <code dir="ltr" class="font-mono">{{ UPDATE_LABEL }}=check</code>
                  </template>
                </i18n-t>
              </div>
              <div
                v-else-if="updatesAllowedFor(container) && container.state !== 'running'"
                class="text-base-content/60 mt-1 text-xs"
              >
                {{ $t("error.start-container-first") }}
              </div>
            </div>
            <span
              v-if="autoUpdates(container, updateMode)"
              class="status-pill status-pill-neutral shrink-0"
              :title="$t('updates.auto-hint')"
            >
              {{ $t("updates.auto") }}
            </span>
          </label>
        </div>
        <p v-else class="text-base-content/60 text-sm">{{ $t("updates.none") }}</p>
      </template>

      <p class="text-base-content/40 text-xs">
        <!-- In server mode Settings → Updates holds the whole answer; elsewhere only the
             label does. -->
        <i18n-t scope="global" v-if="config.mode === 'server'" keypath="auto-update.footnote">
          <template #link>
            <router-link to="/settings/updates" class="link">{{ $t("auto-update.footnote-link") }}</router-link>
          </template>
        </i18n-t>
        <i18n-t scope="global" v-else keypath="updates.auto-footnote">
          <template #label>
            <code dir="ltr" class="font-mono">{{ UPDATE_LABEL }}=auto</code>
          </template>
        </i18n-t>
      </p>
    </div>

    <div
      class="bg-base-100 border-base-content/10 sticky -bottom-6 z-10 -mx-6 mt-auto -mb-6 flex flex-wrap items-center gap-2 border-t px-10 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))]"
    >
      <span v-if="!config.enableUpdates" class="text-base-content/60 me-auto text-xs">
        {{ $t("updates.read-only") }}
      </span>
      <span v-else-if="!showingJob && selfSelected" class="text-base-content/60 me-auto text-xs">
        {{ $t("updates.self-last") }}
      </span>
      <span v-else-if="showingJob && job" class="text-base-content/60 me-auto font-mono text-xs">
        {{ $t("updates.progress", { done: finishedCount, total: job.items.length }) }}
      </span>
      <div class="ms-auto flex items-center gap-2">
        <button
          v-if="!showingJob && config.imageCheckMode !== 'off'"
          type="button"
          class="btn btn-sm"
          :disabled="checking"
          @click="checkAll(true)"
        >
          <span v-if="checking" class="loading loading-spinner size-3.5"></span>
          {{ $t("toolbar.check-for-updates") }}
        </button>
        <button v-if="showingJob && !running" type="button" class="btn btn-sm" @click="showingJob = false">
          {{ $t("updates.back") }}
        </button>
        <button
          v-if="!showingJob && config.enableUpdates"
          type="button"
          class="btn btn-primary btn-sm"
          :disabled="!canUpdate"
          @click="updateSelected"
        >
          {{ $t("updates.update-selected", selectedContainers.length) }}
          <KeyShortcut char="&crarr;" :modifiers="['mod']" class="opacity-60" />
        </button>
      </div>
    </div>
  </div>
</template>

<script lang="ts" setup>
import { Container } from "@/models/Container";
import { appKey } from "@/models/appKey";
import { type BulkUpdateItem, type BulkUpdateStatus, isFinished } from "@/composable/containers/bulkUpdate";
import { updateErrorText } from "@/composable/containers/containerActions";
import {
  DEFAULT_UPDATE_CONTAINERS_MODE,
  UPDATE_LABEL,
  autoUpdates,
  checkOnly,
} from "@/composable/containers/updatePolicy";

// `focus` is a container of the app the drawer was opened for.
const { focus } = defineProps<{ focus?: string }>();

const { containers } = storeToRefs(useContainerStore()) as unknown as { containers: Ref<Container[]> };
const { hosts } = useHosts();
const { checkAll, checking, hasUpdate, isSelf, resultFor } = useImageUpdates();
const { job, running, start, hold } = useBulkUpdate();

// Watching for as long as the drawer is open, so a job started elsewhere (the
// schedule, another tab) shows up here too.
const release = hold();
onScopeDispose(release);

const multipleHosts = computed(() => Object.keys(hosts.value).length > 1);

// Which containers the schedule updates is a server setting; anywhere else only the
// label decides, as it always has.
const { status: setupStatus, fetchStatus } = useSetup();
if (config.mode === "server" && !setupStatus.value) fetchStatus();
const updateMode = computed(() => setupStatus.value?.autoUpdate?.containers ?? DEFAULT_UPDATE_CONTAINERS_MODE);

const candidates = computed(() => containers.value.filter(hasUpdate).sort((a, b) => a.name.localeCompare(b.name)));

// Running containers are selected to begin with, and so is one that appears
// after the drawer opened (a check finishing). A stopped one is listed but cannot
// be selected: it is never updated until someone starts it. Nor can one labelled
// check, which is updated outside Dozzle.
// Without actions, or without the update role, the list is read only: every
// update is still shown, none can be selected. The same goes for one host whose
// agent has actions disabled.
const selectable = (c: Container) => updatesAllowedFor(c) && c.state === "running" && !checkOnly(c);
const focused = containers.value.find((c) => c.id === focus);
// Opened for one app, only that app is selected.
const preselected = (c: Container) => selectable(c) && (!focused || appKey(c) === appKey(focused));
const selected = ref<string[]>([]);
const seen = new Set<string>();
watch(
  candidates,
  (list) => {
    const fresh = list.filter((c) => !seen.has(c.id));
    fresh.forEach((c) => seen.add(c.id));
    const running = fresh.filter(preselected).map((c) => c.id);
    if (running.length) selected.value = [...selected.value, ...running];
  },
  { immediate: true },
);

// A container stopped after it was selected drops out too.
const selectedContainers = computed(() =>
  candidates.value.filter((c) => selectable(c) && selected.value.includes(c.id)),
);
const selfSelected = computed(() => selectedContainers.value.some(isSelf));

const showingJob = ref(!!job.value?.running);
watch(running, (now) => now && (showingJob.value = true));

const finishedCount = computed(() => job.value?.items.filter((i) => isFinished(i.status)).length ?? 0);

const focusEl = ref<HTMLElement>();
onMounted(() => focusEl.value?.scrollIntoView({ block: "center" }));

const root = useTemplateRef<HTMLElement>("root");
const canUpdate = computed(() => !showingJob.value && selectedContainers.value.length > 0 && !running.value);
useSubmitShortcut(root, updateSelected, canUpdate);

function updateSelected() {
  if (!canUpdate.value) return;
  showingJob.value = true;
  start(selectedContainers.value);
}

function pill(status: BulkUpdateStatus) {
  switch (status) {
    case "done":
      return "status-pill-success";
    case "error":
      return "status-pill-error";
    case "rolled-back":
      return "status-pill-warning";
    case "pulling":
    case "recreating":
    case "verifying":
      return "status-pill-primary";
    default:
      return "status-pill-neutral";
  }
}

function tint(item: BulkUpdateItem) {
  switch (item.status) {
    case "done":
      return "bg-success/10 text-success";
    case "error":
      return "bg-error/10 text-error";
    case "rolled-back":
      return "bg-warning/10 text-warning";
    case "queued":
    case "up-to-date":
      return "bg-base-content/5 text-base-content/60";
    default:
      return "bg-info/10 text-info";
  }
}
</script>
