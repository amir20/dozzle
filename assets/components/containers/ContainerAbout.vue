<template>
  <!-- Gives way before the name does, down to the chip: at a smaller shrink the name still loses a fraction of a pixel
       and ellipsizes. The text breaks anywhere so only the chip counts as its minimum width. -->
  <Popover
    hover
    sheet
    class="min-w-min shrink-[99999]"
    panel-class="rounded-box border-base-content/10 bg-base-200 w-88 border shadow-lg"
    :close-on-select="false"
  >
    <template #trigger>
      <button
        type="button"
        class="text-base-content/60 hover:text-base-content relative flex h-6 max-w-full min-w-0 items-center gap-2 font-mono text-xs transition-colors pointer-coarse:after:absolute pointer-coarse:after:inset-x-0 pointer-coarse:after:top-0 pointer-coarse:after:-bottom-3"
        data-testid="container-about"
      >
        <AppTrouble v-if="!historical" class="shrink-0" :status :copies="[container]" />
        <!-- Wraps out of sight when it does not fit: "U…" says nothing. -->
        <span class="flex h-4 min-w-0 flex-wrap overflow-hidden text-start break-all">
          <bdi class="line-clamp-1">{{ version }}</bdi>
          <!-- "Restarting" is already said. -->
          <span v-if="uptime(container) && (historical || status.trouble !== 'restarting')" class="whitespace-pre-wrap"
            >{{ " · " }}<ContainerUptime :container
          /></span>
        </span>
        <span
          v-if="showAlert"
          class="bg-warning/15 text-base-content shrink-0 rounded-full px-2 py-0.5 font-sans font-medium whitespace-nowrap"
          data-testid="update-chip"
        >
          <span class="hidden @lg:inline">{{ updateLabel }}</span>
          <span class="@lg:hidden">{{ $t("toolbar.update") }}</span>
        </span>
      </button>
    </template>
    <template #default="{ open, close }">
      <div v-if="open" class="flex flex-col text-sm">
        <dl class="grid grid-cols-[auto_1fr] items-baseline gap-x-6 gap-y-2.5 px-4 py-3">
          <dt class="text-base-content/60">{{ $t("toolbar.update-tag-label") }}</dt>
          <dd class="truncate text-end font-mono text-xs">
            <ImageUpdateVersions v-if="showAlert && result?.latestVersion" :result />
            <bdi v-else>{{ version }}</bdi>
          </dd>
          <template v-if="uptime(container)">
            <dt class="text-base-content/60">{{ $t("label.status") }}</dt>
            <dd class="text-end"><ContainerUptime :container /></dd>
          </template>
          <dt class="text-base-content/60">{{ $t("label.image") }}</dt>
          <dd class="min-w-0 text-end">
            <button
              type="button"
              class="hover:text-primary inline-flex max-w-full items-center gap-1.5 font-mono text-xs"
              :title="$t('toolbar.copy-image')"
              :aria-label="$t('toolbar.copy-image')"
              @click="copy(image)"
            >
              <!-- The end of the name is what tells two images apart. -->
              <bdi class="truncate">{{ image }}</bdi>
              <mdi:content-copy class="size-3 shrink-0" />
            </button>
          </dd>
          <template v-if="container.url">
            <dt class="text-base-content/60">{{ $t("label.web-page") }}</dt>
            <dd class="min-w-0 truncate text-end">
              <a :href="container.url" target="_blank" rel="noopener noreferrer" class="link link-primary text-xs">
                <bdi>{{ container.url.replace(/^https?:\/\//, "") }}</bdi>
              </a>
            </dd>
          </template>
        </dl>

        <!-- A narrow bar has no room for these. -->
        <MultiContainerStat
          v-if="container.state === 'running'"
          inline
          class="border-base-content/10 border-t @lg:hidden"
          :containers="[container]"
        />

        <div v-if="showAlert" class="border-base-content/10 flex flex-col gap-2 border-t px-4 py-3">
          <ImageUpdateVersions v-if="!result?.latestVersion" :result />
          <button
            v-if="updatable"
            type="button"
            class="btn btn-sm btn-warning"
            :disabled="updating"
            @click="(close(), update())"
          >
            <carbon:upgrade /> {{ updateLabel }}
          </button>
          <div class="flex flex-wrap justify-between gap-2">
            <a
              v-if="releaseNotesUrl"
              :href="releaseNotesUrl"
              target="_blank"
              rel="noreferrer noopener"
              class="btn btn-ghost btn-xs"
            >
              <mdi:script-text-outline /> {{ $t("toolbar.view-release-notes") }}
            </a>
            <button type="button" class="btn btn-ghost btn-xs" @click="dismiss()">
              <mdi:bell-off-outline /> {{ $t("toolbar.dismiss-update") }}
            </button>
          </div>
        </div>
      </div>
    </template>
  </Popover>
</template>

<script lang="ts" setup>
import { type Container, uptime } from "@/models/Container";
import { appStatus } from "@/models/appStatus";

const { container, historical = false } = defineProps<{ container: Container; historical?: boolean }>();

const { t } = useI18n();
const { copy } = useCopy();
const { latestRelease } = useAnnouncements();
const { result, showAlert, updatable, updating, isSelf, update, dismiss } = useImageUpdate(
  toRef(() => container),
  toRef(() => historical),
);

const image = computed(() => stripImageDigest(container.image));
const status = computed(() => appStatus({ key: "", copies: [container] }));
const version = computed(() => runningVersion(container));

const updateLabel = computed(() => {
  const latest = result.value?.latestVersion;
  // An image rebuilt under the same version has no newer number to name.
  return latest && latest !== result.value?.currentVersion
    ? t("toolbar.update-to", { version: latest })
    : t("toolbar.update-available");
});

// Dozzle's own come from the release check, which can point at the exact release.
const releaseNotesUrl = computed(() =>
  isSelf.value
    ? (latestRelease.value?.htmlUrl ?? "https://github.com/amir20/dozzle/releases")
    : container.releaseNotesUrl,
);
</script>
