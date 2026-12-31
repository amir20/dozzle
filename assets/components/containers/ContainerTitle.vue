<template>
  <div class="@container flex min-w-0 flex-1 items-center gap-1.5 md:gap-2">
    <div class="inline-flex min-w-0 items-center text-sm">
      <!-- daisyUI insets breadcrumbs with a -0.25rem margin plus a matching
           0.25rem list padding. That pair is not accounted for in the intrinsic
           width, so the truncating name below always came up 4px short and
           ellipsized even with the whole row free. Zeroing both keeps the text
           at the same x and gives it back those 4px. -->
      <div class="breadcrumbs ms-0 min-w-0 overflow-x-visible p-0 font-mono">
        <ul class="ps-0">
          <li v-if="config.hosts.length > 1" class="font-thin max-md:hidden">
            {{ container.hostLabel }}
          </li>
          <li class="min-w-0">
            <!-- Leads with the same icon the sidebar row carries, so health reads
                 in the one place the eye already looks for it. -->
            <!-- The anchor is inline-block, so it sizes to its content and silently overflows this
                 shrunken li; AppMenu caps it at the li's width so the name truncates instead. -->
            <!-- The div keeps the breadcrumb's own `li > *` rules off the popover, which would hold it open. -->
            <div class="min-w-0">
              <AppMenu :app :container="onApp ? undefined : container" #default="{ menu }">
                <!-- Ghost until hover: the name is the page title, and a
                   permanent button frame made it read as one more chip. -->
                <component
                  :is="menu ? 'button' : 'div'"
                  class="flex min-w-0 items-center gap-1.5"
                  :class="{ 'btn btn-ghost btn-xs md:btn-sm max-w-full px-1.5': menu }"
                  :type="menu ? 'button' : undefined"
                >
                  <ContainerIcon v-bind="iconProps" class="size-4 shrink-0" />
                  <span class="truncate">{{ name }}</span>
                  <mdi:chevron-down v-if="menu" class="text-base-content/50 shrink-0" />
                </component>
              </AppMenu>
            </div>
          </li>
        </ul>
      </div>
    </div>
    <!-- Sits after the name so the name leads the row, and carries the same map-pin the
         sidebar's "Pinned" section uses: a star here and a pin there read as two unrelated
         features, which is why people never found this. The word "Pin" would cost too much
         of the row, so the labelled copy of this lives in the toolbar menu, which is
         the only copy a phone gets: there the name needs the room more. -->
    <button
      v-if="pinnable"
      class="icon-btn shrink-0 max-md:hidden"
      :class="pinned ? 'text-secondary' : 'text-base-content/40 hover:text-base-content'"
      :aria-pressed="pinned"
      :title="pinned ? $t('toolbar.unpin') : $t('toolbar.pin')"
      :aria-label="pinned ? $t('toolbar.unpin') : $t('toolbar.pin')"
      @click="pinned = !pinned"
    >
      <ph:map-pin-simple-fill v-if="pinned" class="size-4" />
      <ph:map-pin-simple v-else class="size-4" />
    </button>

    <ContainerLink :container="container" />
    <!-- A hint to go edit a compose file is desk work; on a phone it only costs the name. -->
    <ContainerLinkHint v-if="!isMobile" :container="container" />
    <VolumeWarning :container="container" />
    <!-- The image is reference material, not a control: plain dimmed text keeps
         it out of the name's way, and the copy affordance appears on hover.
         No width cap: it takes whatever the row has left, and shrink-4 makes it
         give up space well before the name does when the row gets tight. -->
    <button
      class="group text-base-content/45 hover:text-base-content/80 hidden min-w-0 shrink-4 cursor-copy items-center gap-1.5 font-mono text-xs transition-colors @md:inline-flex"
      :title="$t('toolbar.copy-image')"
      :aria-label="$t('toolbar.copy-image')"
      @click="copyImage"
    >
      <span class="truncate">{{ imageTag }}</span>
      <span
        v-if="container.imageVersion"
        class="text-base-content/35 min-w-0 truncate"
        :title="$t('toolbar.image-version', { image: isolate(imageTag), version: isolate(container.imageVersion) })"
        >({{ container.imageVersion }})</span
      >
      <mdi:content-copy class="size-3 shrink-0 opacity-0 transition-opacity group-hover:opacity-100" />
    </button>
  </div>
</template>

<script lang="ts" setup>
import { Container } from "@/models/Container";
import { appKey } from "@/models/appKey";

const { container, pinnable = true } = defineProps<{ container: Container; pinnable?: boolean }>();

const { copy } = useCopy();

// An update renames the old container before it removes it.
const name = computed(() => baseContainerName(container.name));
const iconProps = computed(() => ({ state: container.state, health: container.health, slug: container.icon }));

const imageTag = computed(() => stripImageDigest(container.image));

async function copyImage() {
  await copy(imageTag.value);
}

const pinned = usePinnedContainer(() => container);

const store = useContainerStore();
const routeApp = useRouteApp();
// A pinned column keeps its own container while an app's page is open next to it.
const onApp = computed(() => !!app.value && routeApp.value?.key === app.value.key);
// A removed container has lost the labels that name its app, but not its own name.
const app = computed(
  () =>
    store.appByKey(appKey(container)) ??
    store.apps.find((a) => a.all.some((c) => c.name === name.value && (c.isSwarm || c.host === container.host))),
);
</script>

<style scoped></style>
