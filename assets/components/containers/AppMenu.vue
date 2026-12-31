<template>
  <Popover
    v-if="live.length || past.some((r) => r.id !== current)"
    class="max-w-full min-w-0"
    sheet
    panel-class="rounded-box bg-base-100 border-base-content/20 w-max border p-1 shadow-sm"
    @open="loadOnce"
  >
    <template #trigger><slot :menu="true"></slot></template>
    <ul class="menu w-full p-0">
      <!-- The app's one log, which is what its page shows; the rest narrow it to a single container. -->
      <li v-if="app">
        <router-link
          :to="appHref(app.path)"
          :class="{ 'menu-active': !current }"
          class="grid grid-cols-[auto_1fr] items-center gap-x-3"
          data-testid="app-all"
        >
          <octicon:container-24 class="size-3" />
          <span class="font-sans text-xs">{{ $t("label.all-containers") }}</span>
        </router-link>
      </li>
      <li v-for="other in live" :key="other.id">
        <router-link
          :to="{ name: '/container/[id]', params: { id: other.id } }"
          :class="{ 'menu-active': other.id === current }"
          class="grid grid-cols-[auto_1fr_auto] items-center gap-x-3"
          :title="other.isSwarm ? other.swarmId : other.name"
        >
          <div
            class="status data-[state=exited]:status-error data-[state=running]:status-success data-[state=paused]:status-warning"
            :data-state="other.state"
          ></div>
          <div class="flex flex-col leading-tight">
            <span class="font-mono text-xs">{{ sameName ? other.id.slice(0, 12) : other.name }}</span>
            <span class="text-base-content/50 font-sans text-[11px]">
              {{ imageTag(other.image) }}<template v-if="showHost"> · {{ other.hostLabel }}</template>
            </span>
          </div>
          <div class="flex flex-col text-end font-sans leading-tight">
            <span class="text-xs">{{ other.state }}</span>
            <RelativeTime :date="lastTransition(other)" class="text-base-content/50 text-[11px]" />
          </div>
        </router-link>
      </li>
      <!-- Removed ones, newest first: their logs open read-only. -->
      <li v-for="gone in past.slice(0, shown)" :key="gone.id">
        <router-link
          :to="{ name: '/container/[id]', params: { id: gone.id } }"
          :class="{ 'menu-active': gone.id === current }"
          class="grid grid-cols-[auto_1fr_auto] items-center gap-x-3"
          :title="gone.name"
        >
          <mdi:trash-can-outline class="text-base-content/50 size-3" />
          <div class="flex flex-col leading-tight">
            <span class="text-base-content/70 font-mono text-xs">
              {{ sameName ? gone.id.slice(0, 12) : baseContainerName(gone.name) }}
            </span>
            <span class="text-base-content/50 font-sans text-[11px]">{{ imageTag(gone.image) }}</span>
          </div>
          <div class="flex flex-col text-end font-sans leading-tight">
            <span class="text-base-content/70 text-xs">{{ $t("removed-container.pill") }}</span>
            <RelativeTime :date="new Date(gone.removedAt)" class="text-base-content/50 text-[11px]" />
          </div>
        </router-link>
      </li>
      <!-- stop: the menu stays open. -->
      <li v-if="past.length > shown">
        <button
          type="button"
          class="text-base-content/60 justify-center text-xs"
          data-testid="removed-older"
          @click.stop="shown += PAGE"
        >
          {{ $t("removed-container.older", { count: past.length - shown }) }}
        </button>
      </li>
    </ul>
  </Popover>
  <slot v-else :menu="false"></slot>
</template>

<script lang="ts" setup>
import { type Container, isStopped, lastTransition } from "@/models/Container";
import { type App, appHref, appKey } from "@/models/appKey";
import { imageTag } from "@/models/ContainerUpdate";
import { usePastContainers } from "@/composable/containers/pastContainers";

// `container` is the one a single container's page shows. Without it the page is the app's.
const { app, container } = defineProps<{ app?: App; container?: Container }>();

const PAGE = 5;
const shown = ref(PAGE);

// The only copy opens the app's page, so it has no row of its own.
const live = computed(() => {
  if (!app) return [];
  const [only, ...rest] = app.copies;
  return app.all
    .filter((c) => rest.length > 0 || c.id !== only.id)
    .sort((a, b) => Number(isStopped(a)) - Number(isStopped(b)) || +b.created - +a.created);
});
const current = computed(() => container?.id);

// A removed container whose app is gone too still lists the others that ran under its name.
const { past, load } = usePastContainers(computed(() => app ?? { key: appKey(container!), all: [container!] }));

let loaded = false;
async function loadOnce() {
  if (loaded) return;
  loaded = true;
  try {
    await load();
  } catch (e) {
    // A menu with only the local records is still a menu.
    console.warn(e);
  }
}
// The page keeps this component when it moves to another container.
watch(
  () => app?.key ?? container?.id,
  () => {
    loaded = false;
    shown.value = PAGE;
    // With one container, whether there is a menu at all depends on the answer.
    if (live.value.length === 0) loadOnce();
  },
  { immediate: true },
);

const sameName = computed(() => new Set(live.value.map((c) => c.name)).size <= 1);
const showHost = computed(() => new Set(live.value.map((c) => c.hostLabel)).size > 1);
</script>
