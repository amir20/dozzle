<template>
  <div class="@container flex min-w-0 flex-1 items-center gap-1.5 md:gap-2">
    <!-- On a phone what runs goes under the name instead of after it. -->
    <div class="flex min-w-0 text-sm max-sm:flex-col max-sm:py-1.5 sm:items-center sm:gap-2">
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
                  :class="{
                    'btn btn-ghost btn-xs md:btn-sm relative max-w-full px-1.5 pointer-coarse:after:absolute pointer-coarse:after:inset-x-0 pointer-coarse:after:-top-2 pointer-coarse:after:bottom-0':
                      menu,
                  }"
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
      <ContainerAbout :container :historical class="max-sm:ps-6.5" />
    </div>
    <!-- Sits after the name so the name leads the row, and carries the same map-pin the
         sidebar's "Pinned" section uses: a star here and a pin there read as two unrelated
         features. Only a pinned one shows it: pinning is a labelled row in the toolbar
         menu, and the bar stays quiet for everything else. -->
    <button
      v-if="pinnable && pinned"
      class="icon-btn text-secondary shrink-0 max-md:hidden"
      :title="$t('toolbar.unpin')"
      :aria-label="$t('toolbar.unpin')"
      @click="pinned = false"
    >
      <ph:map-pin-simple-fill class="size-4" />
    </button>

    <ContainerLink :container="container" />
    <!-- A hint to go edit a compose file is desk work; on a phone it only costs the name. -->
    <ContainerLinkHint v-if="!isMobile" :container="container" />
    <VolumeWarning :container="container" />
  </div>
</template>

<script lang="ts" setup>
import { Container } from "@/models/Container";
import { appKey } from "@/models/appKey";

const {
  container,
  pinnable = true,
  historical = false,
} = defineProps<{ container: Container; pinnable?: boolean; historical?: boolean }>();

// An update renames the old container before it removes it.
const name = computed(() => baseContainerName(container.name));
const iconProps = computed(() => ({ state: container.state, health: container.health, slug: container.icon }));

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
