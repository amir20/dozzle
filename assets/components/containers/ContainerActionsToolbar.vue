<template>
  <Popover hover sheet placement="bottom-end" panel-class="log-menu-panel">
    <template #trigger>
      <button type="button" class="icon-btn btn btn-ghost btn-sm relative w-8 px-0" data-testid="log-actions">
        <mdi:dots-vertical class="size-4" />
        <span
          v-if="showImageUpdateAlert"
          class="absolute end-0.5 top-0.5 flex size-1.5"
          :title="$t('toolbar.update-available')"
        >
          <span class="bg-warning absolute size-full rounded-full opacity-75 motion-safe:animate-ping"></span>
          <span class="bg-warning relative size-full rounded-full"></span>
        </span>
        <!-- On a phone the menu is the only door to the alerts panel, so the dot
             that door carries shows on the closed menu too. -->
        <span
          v-else-if="cloudLinked && isMobile && unseenAlerts"
          class="bg-warning absolute end-0.5 top-0.5 size-1.5 rounded-full"
        ></span>
      </button>
    </template>
    <ul class="menu log-menu w-full p-0">
      <li class="section" v-if="!historical || hasComplexLogs">{{ $t("toolbar.section-logs") }}</li>
      <li v-if="!historical">
        <a @click="showSearch = true">
          <mdi:magnify /> {{ $t("toolbar.search") }}
          <KeyShortcut char="f" :modifiers="['mod']" />
        </a>
      </li>
      <!-- The title bar's pin is icon-only to keep the row short, so this is where the
           feature is actually named. Menu rows are what people scan when hunting. -->
      <li>
        <a @click="pinned = !pinned">
          <ph:map-pin-simple-fill v-if="pinned" class="text-secondary" />
          <ph:map-pin-simple v-else />
          {{ pinned ? $t("toolbar.unpin") : $t("toolbar.pin") }}
          <KeyShortcut v-if="isMainView" char="p" />
        </a>
      </li>
      <li v-if="!historical">
        <a @click="clear()">
          <mdi:trash-can-outline /> {{ $t("toolbar.clear") }}
          <KeyShortcut char="l" :modifiers="['shift', 'mod']" />
        </a>
      </li>
      <li v-if="hasComplexLogs">
        <a @click="openAnalytics()">
          <ph:file-sql /> {{ $t("analytics.title") }}
          <KeyShortcut v-if="isMainView" char="s" />
        </a>
      </li>
      <!-- A phone has no rail strip, so this one row is the way into all three
           panels: named for Cloud rather than chat, carrying the alerts dot the
           strip would have shown, and opening where the reader needs to look. -->
      <li v-if="cloudLinked && isMobile">
        <a @click="openCloud(unseenAlerts)">
          <mdi:cloud-outline /> {{ $t("cloud.title") }}
          <span v-if="unseenAlerts" class="bg-warning ms-auto size-1.5 rounded-full"></span>
        </a>
      </li>
      <li v-else-if="cloudLinked">
        <a @click="openRail('chat')">
          <mdi:message-outline /> {{ $t("cloud-chat.title") }}
          <KeyShortcut v-if="isMainView" char="." />
        </a>
      </li>
      <!-- The filter chip in the title bar carries these where it fits; a phone and a
           pinned column have no room for it, so they land here instead. Time is phone
           only: a range is a route, and a pinned column picking one would move the
           main view instead. -->
      <template v-if="filters">
        <li class="section">{{ $t("toolbar.section-filters") }}</li>
        <LogTimeRows v-if="!historical && isMobile" nested :container :range="timeRange" :anchor />
        <LogFilterRows />
      </template>

      <LogVolumeRow />
      <LogExportRows :containers="[container]" :name="container.name" :shortcuts="isMainView" />
      <li>
        <a @click="copyPermalink()">
          <mdi:link-variant />
          {{ $t("toolbar.copy-permalink") }}
        </a>
      </li>

      <!-- Container Actions (Enabled via config) -->
      <li class="section" v-if="!historical">{{ $t("toolbar.section-container") }}</li>
      <li v-if="!historical">
        <a @click="showDrawer(ContainerInspect, { container })">
          <mdi:information-outline /> {{ $t("toolbar.inspect") }}
          <KeyShortcut v-if="isMainView" char="i" />
        </a>
      </li>
      <template v-if="actionsAllowed && !historical">
        <!-- Kubernetes has no stop or start for one container, only restart. -->
        <li v-if="canStartStop && power">
          <button
            @click="ask('stop', $event)"
            :disabled="actionStates.stop || actionStates.restart"
            v-if="power === 'stop'"
          >
            <carbon:stop-filled-alt /> {{ $t(shift ? "toolbar.stop-now" : "toolbar.stop") }}
          </button>

          <button @click="start()" :disabled="actionStates.start || actionStates.restart" v-else>
            <carbon:play /> {{ $t("toolbar.start") }}
          </button>
        </li>
        <li v-if="canRestart(container)">
          <button @click="ask('restart', $event)" :disabled="disableRestart">
            <carbon:restart
              :class="{
                'animate-spin': actionStates.restart,
                'text-secondary': actionStates.restart,
              }"
            />
            {{ $t(shift ? "toolbar.restart-now" : "toolbar.restart") }}
          </button>
        </li>
        <!-- Restart above replaces this one pod; this rolls every pod of the workload. -->
        <li v-if="workload">
          <button @click="rolloutRestart(workload)" :disabled="rollingOut" :title="`${workload.kind}/${workload.name}`">
            <carbon:renew :class="{ 'animate-spin': rollingOut, 'text-secondary': rollingOut }" />
            {{ $t("toolbar.rollout-restart", { kind: workload.kind }) }}
          </button>
        </li>
        <li v-if="imageUpdatable">
          <button @click="update({ self: isSelfContainer })" :disabled="actionStates.update">
            <carbon:upgrade />
            {{ container.isSwarm ? $t("toolbar.update-service") : $t("toolbar.update") }}
            <span v-if="showImageUpdateAlert" class="bg-warning size-1.5 rounded-full"></span>
          </button>
        </li>
        <li v-if="canUpdateToTag(container)">
          <button @click="tagDialog?.open(container)" :disabled="actionStates.update" data-testid="update-to-tag">
            <carbon:tag /> {{ $t("toolbar.update-to-tag") }}
          </button>
        </li>
      </template>

      <template v-if="shellAllowed && !historical">
        <li>
          <a @click="showDrawer(Terminal, { container, action: 'attach' }, 'lg')">
            <ri:terminal-window-fill />
            {{ $t("toolbar.attach") }}
            <KeyShortcut v-if="isMainView" char="a" />
          </a>
        </li>
        <li>
          <a @click="showDrawer(Terminal, { container, action: 'exec' }, 'lg')">
            <material-symbols:terminal />
            {{ $t("toolbar.shell") }}
            <KeyShortcut v-if="isMainView" char="e" />
          </a>
        </li>
      </template>

      <!-- Manual mode never checks on its own, so the only way to reach a
           registry is this. Automatic mode reports the last result instead. -->
      <template v-if="imageCheckState === 'check'">
        <li class="section">{{ $t("toolbar.section-image") }}</li>
        <li>
          <a @click.stop="checkImageUpdate(true)">
            <carbon:upgrade :class="{ 'animate-spin': checkingImageUpdate }" />
            {{ checkingImageUpdate ? $t("toolbar.checking-for-updates") : $t("toolbar.check-for-updates") }}
          </a>
        </li>
      </template>

      <template v-if="imageCheckState === 'checking'">
        <li class="section flex-row items-center gap-1.5">
          <carbon:upgrade class="size-3 animate-spin" /> {{ $t("toolbar.checking-for-updates") }}
        </li>
      </template>

      <template v-if="imageCheckState === 'none'">
        <li class="section flex-row items-center gap-1.5">
          <mdi:check class="size-3" /> {{ $t("toolbar.no-updates") }}
        </li>
      </template>

      <!-- Shown regardless of actions: an update is worth knowing about even
           when Dozzle cannot apply it. -->
      <template v-if="imageCheckState === 'available'">
        <li class="section warn flex-row items-center gap-1.5">
          <span class="relative flex size-1.5">
            <span class="bg-warning absolute size-full rounded-full opacity-75 motion-safe:animate-ping"></span>
            <span class="bg-warning relative size-full rounded-full"></span>
          </span>
          {{ $t("toolbar.update-available") }}
        </li>
        <li v-if="imageUpdateResult?.latestVersion || imageUpdateResult?.versionReason" class="pointer-events-none">
          <ImageUpdateVersions :result="imageUpdateResult" />
        </li>
        <li v-if="releaseNotesUrl">
          <a :href="releaseNotesUrl" target="_blank" rel="noreferrer noopener">
            <mdi:script-text-outline /> {{ $t("toolbar.view-release-notes") }}
          </a>
        </li>
        <li>
          <a @click="copyImageReference()"> <mdi:content-copy /> {{ $t("toolbar.copy-image") }} </a>
        </li>
        <li>
          <a @click="dismissImageUpdate()"> <mdi:bell-off-outline /> {{ $t("toolbar.dismiss-update") }} </a>
        </li>
      </template>
    </ul>
    <ContainerActionConfirm v-model:plan="pending" skip-hint @confirm="confirm" />
    <UpdateToTagDialog ref="tagDialog" @confirm="(tag, target) => update({ tag, target, self: isSelf(target) })" />
  </Popover>
</template>

<script lang="ts" setup>
import { momentOf } from "@/composable/logs/timeRange";
import type { Shortcut } from "@/composable/ui/keys";
import { Container, canRestart, powerAction } from "@/models/Container";
import { canUpdateToTag, isSelf } from "@/composable/containers/imageUpdate";
import UpdateToTagDialog from "./UpdateToTagDialog.vue";
// Drawer-only, and it drags in apache-arrow; loading it eagerly put both on every log view.
const LogAnalytics = defineAsyncComponent(() => import("@/components/logs/LogAnalytics.vue"));
import Terminal from "./Terminal.vue";
import ContainerInspect from "./ContainerInspect.vue";
import MdiChartBoxOutline from "~icons/mdi/chart-box-outline";
import MdiNotificationClearAll from "~icons/mdi/notification-clear-all";

const { showSearch } = useSearchFilter();
const { linked: cloudLinked } = useCloudSurface();
const { openRail, openCloud } = useCloudRail();
const { unseen: unseenAlerts } = useViewAlerts();
const { hasComplexLogs, timeRange, caughtUp } = useLoggingContext();
// Reading the past is not live, as in the title bar's chip.
const anchor = computed(() => (caughtUp.value ? undefined : momentOf(timeRange.value)));
const showDrawer = useDrawer();

const {
  container,
  historical = false,
  filters = false,
} = defineProps<{
  container: Container;
  historical?: boolean;
  /** Carry the time, stream and level rows, for where the filter chip is not shown. */
  filters?: boolean;
}>();
const emit = defineEmits<{ clear: [] }>();
const clear = () => emit("clear");
const { actionStates, pending, ask, confirm, start, update } = useContainerActions(toRef(() => container));
const tagDialog = useTemplateRef<InstanceType<typeof UpdateToTagDialog>>("tagDialog");
const canStartStop = config.mode !== "k8s";
// Shift+click skips the confirm, so the menu says so while shift is down.
const shift = useKeyModifier("Shift");
const actionsAllowed = computed(() => actionsAllowedFor(container));
const shellAllowed = computed(() => shellAllowedOn(container.host));
const workload = computed(() => containerWorkload(container));
const { restarting: rollingOut, rolloutRestart } = useRolloutRestart();
const {
  showAlert: showImageUpdateAlert,
  isSelf: isSelfContainer,
  updatable: imageUpdatable,
  dismiss: dismissImageUpdate,
  check: checkImageUpdate,
  checking: checkingImageUpdate,
  result: imageUpdateResult,
} = useImageUpdate(
  toRef(() => container),
  toRef(() => historical),
);
// What the menu should say about image updates. Anything not actionable
// (pinned, locally built, private registry, a failed check) shows nothing
// rather than adding a dead row to the menu.
const imageCheckState = computed(() => {
  if (config.imageCheckMode === "off" || historical) return "hidden";
  if (showImageUpdateAlert.value) return "available";
  if (config.imageCheckMode === "manual") return "check";
  if (checkingImageUpdate.value) return "checking";
  return imageUpdateResult.value?.status === "up-to-date" ? "none" : "hidden";
});

// Release notes are worth reading before an update. Dozzle's own come from the
// release check, which can point at the exact release; anything else uses
// whatever its image labels lead to.
const { latestRelease } = useAnnouncements();
const releaseNotesUrl = computed(() =>
  isSelfContainer.value
    ? (latestRelease.value?.htmlUrl ?? "https://github.com/amir20/dozzle/releases")
    : container.releaseNotesUrl,
);

const router = useRouter();
const { copy } = useCopy();

async function copyPermalink() {
  const url = router.resolve({
    name: "/show",
    query: { name: container.name, host: container.host },
  }).href;

  await copy(new URL(url, window.location.origin).href);
}

async function copyImageReference() {
  await copy(container.image, { message: escapeHtml(container.image) });
}

// A pinned column mounts its own toolbar; only the page's acts on a key, or one press
// would open a drawer per column.
const isMainView = isViewContextOwner();
const canShell = computed(() => isMainView && shellAllowed.value && !historical);
const openAnalytics = () => showDrawer(LogAnalytics, { containers: [container] }, "lg");
const openTerminal = (action: "attach" | "exec") => showDrawer(Terminal, { container, action }, "lg");

const { t } = useI18n();

// What this view offers the command palette, with the keys that do the same here.
if (isMainView) {
  provideViewCommands(() => [
    ...(hasComplexLogs.value
      ? [
          {
            id: "view.analytics",
            section: "view" as const,
            icon: MdiChartBoxOutline,
            title: t("command-palette.open-analytics"),
            keywords: "analytics sql query table duckdb",
            shortcut: { key: "s" } satisfies Shortcut,
            perform: openAnalytics,
          },
        ]
      : []),
    // Historical logs are not a stream, and their view has nothing to clear.
    ...(historical
      ? []
      : [
          {
            id: "view.clear",
            section: "view" as const,
            icon: MdiNotificationClearAll,
            title: t("command-palette.clear-logs"),
            keywords: "clear empty reset logs",
            shortcut: { key: "l", modifiers: ["shift", "mod"] } satisfies Shortcut,
            perform: clear,
          },
        ]),
  ]);
}

useLetterShortcut("s", openAnalytics, () => isMainView && hasComplexLogs.value);
useLetterShortcut("i", () => showDrawer(ContainerInspect, { container }), isMainView && !historical);
useLetterShortcut("p", () => (pinned.value = !pinned.value), isMainView);
useLetterShortcut("a", () => openTerminal("attach"), canShell);
useLetterShortcut("e", () => openTerminal("exec"), canShell);

// The chords the letters replaced, kept working for one release.
const legacyChord = (enabled: () => boolean, run: () => void) => (e: KeyboardEvent) => {
  if ((e.ctrlKey || e.metaKey) && e.shiftKey && enabled()) {
    run();
    e.preventDefault();
  }
};
onKeyStroke(
  ["f", "F"],
  legacyChord(() => isMainView && hasComplexLogs.value, openAnalytics),
);
onKeyStroke(
  ["a", "A"],
  legacyChord(
    () => canShell.value,
    () => openTerminal("attach"),
  ),
);
onKeyStroke(
  ["e", "E"],
  legacyChord(
    () => canShell.value,
    () => openTerminal("exec"),
  ),
);

const pinned = usePinnedContainer(() => container);

// Nothing to act on once the container is deleted, and Docker will not start a paused one.
const power = computed(() => powerAction(container));
const disableRestart = computed(() => actionStates.stop || actionStates.start || actionStates.restart);
</script>
