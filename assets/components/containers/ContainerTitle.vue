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
            <div v-if="siblingCount <= 1" class="flex min-w-0 items-center gap-1.5">
              <ContainerIcon v-bind="iconProps" class="size-4 shrink-0" />
              <span class="truncate">{{ name }}</span>
            </div>
            <div v-else class="min-w-0">
              <!-- The anchor is inline-block, so it sizes to its content and silently
                   overflows this shrunken li: the button spilled past the row and the next
                   control painted over its caret. max-w-full puts it back under the li's
                   width so the name truncates instead. -->
              <Popover
                class="max-w-full min-w-0"
                panel-class="rounded-box bg-base-100 border-base-content/20 w-max border p-1 shadow-sm"
              >
                <template #trigger>
                  <!-- Ghost until hover: the name is the page title, and a
                       permanent button frame made it read as one more chip. -->
                  <button type="button" class="btn btn-ghost btn-xs md:btn-sm max-w-full min-w-0 px-1.5">
                    <ContainerIcon v-bind="iconProps" class="size-4 shrink-0" />
                    <span class="truncate">{{ name }}</span>
                    <!-- The count and caret are the only affordance for the menu, so they
                         must survive a long image tag squeezing this button. -->
                    <span class="badge badge-xs badge-neutral shrink-0 font-sans">{{ siblingCount }}</span>
                    <mdi:chevron-down class="text-base-content/50 shrink-0" />
                  </button>
                </template>
                <ul class="menu w-full p-0">
                  <li class="menu-title px-2 py-1 text-xs">
                    {{ $t("label.container", siblingCount) }}
                  </li>
                  <li v-for="other in sameNameContainers" :key="other.id">
                    <router-link
                      :to="{ name: '/container/[id]', params: { id: other.id } }"
                      :class="{ 'menu-active': other.id === container.id }"
                      class="grid grid-cols-[auto_1fr_auto] items-center gap-x-3"
                      :title="other.isSwarm ? other.swarmId : other.name"
                    >
                      <div
                        class="status data-[state=exited]:status-error data-[state=running]:status-success data-[state=paused]:status-warning"
                        :data-state="other.state"
                      ></div>
                      <div class="flex flex-col leading-tight">
                        <span class="font-mono text-xs">{{ other.id.slice(0, 12) }}</span>
                        <span v-if="showHost" class="text-base-content/50 font-sans text-[11px]">
                          {{ other.hostLabel }}
                        </span>
                      </div>
                      <div class="flex flex-col text-end font-sans leading-tight">
                        <span class="text-xs">{{ other.state }}</span>
                        <RelativeTime :date="lastTransition(other)" class="text-base-content/50 text-[11px]" />
                      </div>
                    </router-link>
                  </li>
                  <!-- Removed ones of the same name, newest first: their logs open read-only. -->
                  <li v-for="gone in shownRemoved" :key="gone.id">
                    <router-link
                      :to="{ name: '/container/[id]', params: { id: gone.id } }"
                      active-class="menu-active"
                      class="grid grid-cols-[auto_1fr_auto] items-center gap-x-3"
                      :title="gone.name"
                    >
                      <mdi:trash-can-outline class="text-base-content/50 size-3" />
                      <span class="text-base-content/70 font-mono text-xs">{{ gone.id.slice(0, 12) }}</span>
                      <div class="flex flex-col text-end font-sans leading-tight">
                        <span class="text-base-content/70 text-xs">{{ $t("removed-container.pill") }}</span>
                        <RelativeTime :date="new Date(gone.removedAt)" class="text-base-content/50 text-[11px]" />
                      </div>
                    </router-link>
                  </li>
                  <!-- Past the first few, older ones load from Cloud on demand. stop: the menu stays open. -->
                  <li v-if="olderCount > 0">
                    <button
                      type="button"
                      class="text-base-content/60 justify-center text-xs"
                      data-testid="removed-older"
                      :disabled="history.loading.value"
                      @click.stop="showOlder"
                    >
                      {{ $t("removed-container.older", { count: olderCount }) }}
                    </button>
                  </li>
                </ul>
              </Popover>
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
import { Container, lastTransition } from "@/models/Container";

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
const sameNameContainers = useSameNameContainers(() => container);

// Removed ones of the same name: the store's own day, and what Cloud remembers past it
// (as far back as the plan keeps logs). A container just destroyed is still in the live
// list until its host relists, so a record whose id is listed there already is not a second row.
const { removedContainers } = storeToRefs(useContainerStore());
const PAGE = 5;
const history = useRemovedHistory(() => ({ name: container.name }), PAGE);
const removedSiblings = computed(() => {
  const live = new Set(sameNameContainers.value.map((c) => c.id));
  return mergeRemoved(removedContainers.value, history.items.value).filter(
    (r) => !live.has(r.id) && baseContainerName(r.name) === container.name,
  );
});

// The newest few, then a row that shows the next few, loading them when Cloud has to.
const shown = ref(PAGE);
watch(
  () => container.name,
  () => (shown.value = PAGE),
);
const shownRemoved = computed(() => removedSiblings.value.slice(0, shown.value));
// Cloud's list holds what the store does, so the larger of the two counts is the
// number of removed namesakes, not their sum.
const removedCount = computed(() =>
  Math.max(removedSiblings.value.length, history.items.value.length + history.remaining.value),
);
const olderCount = computed(() => Math.max(removedCount.value - shown.value, 0));
async function showOlder() {
  if (removedSiblings.value.length < shown.value + PAGE) await history.loadMore();
  shown.value += PAGE;
}

// Every container of this name, the page's own counted once whether or not a list holds
// it: a removed page Cloud named has no local record, and its live namesake must still
// make a menu.
const siblingCount = computed(() => {
  const ids = new Set([
    container.id,
    ...sameNameContainers.value.map((c) => c.id),
    ...removedSiblings.value.map((r) => r.id),
  ]);
  return ids.size + removedCount.value - removedSiblings.value.length;
});

// Same-name containers are usually the same service restarted, so the host only tells them
// apart when they actually differ.
const showHost = computed(() => new Set(sameNameContainers.value.map((c) => c.hostLabel)).size > 1);
</script>

<style scoped></style>
