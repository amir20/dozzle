<template>
  <Popover
    v-if="live.length > 1 || past.some((r) => r.id !== current)"
    class="max-w-full min-w-0"
    sheet
    panel-class="rounded-box bg-base-100 border-base-content/20 w-max min-w-64 border p-2 shadow-sm"
    @open="loadOnce"
  >
    <template #trigger><slot :menu="true"></slot></template>
    <!-- Drawn like the app's group in the left nav: the same rows, icons and order. -->
    <ul class="space-y-px font-sans">
      <!-- The app's one log, which is what its page shows; the rest narrow it to a single container. -->
      <NavItem
        v-if="app"
        :to="appHref(app.path)"
        :label="$t('label.all-containers')"
        active-class=""
        :class="{ 'is-active': !current }"
        data-testid="app-all"
      >
        <template #icon><octicon:container-24 class="size-4" /></template>
        <template #trailing v-if="app.copies.length > 1">
          <span class="text-base-content/50 text-xs tabular-nums">{{ app.copies.length }}</span>
        </template>
      </NavItem>
      <li>
        <ul class="border-base-content/10 space-y-px" :class="{ 'ms-4 border-s ps-1': app }">
          <NavItem
            v-for="row in rows"
            :key="row.id"
            :to="{ name: '/container/[id]', params: { id: row.id } }"
            :label="row.label"
            :title="row.title"
            active-class=""
            :class="{ 'is-active': row.id === current, 'text-base-content/40': row.state === 'deleted' }"
          >
            <template #icon>
              <ContainerIcon :state="row.state" :health="row.health" :slug="row.icon" class="size-5" />
            </template>
            <template #trailing>
              <span class="text-base-content/50 ps-4 text-xs">
                {{ row.detail }} · <RelativeTime :date="row.since" />
              </span>
            </template>
          </NavItem>
          <!-- stop: the menu stays open. -->
          <NavItem
            v-if="past.length > shown"
            :label="$t('removed-container.older', { count: past.length - shown })"
            class="text-base-content/40"
            data-testid="removed-older"
            @click.stop="shown += PAGE"
          >
            <template #icon><RemovedIcon class="size-4" /></template>
          </NavItem>
        </ul>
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

const live = computed(() =>
  (app?.all ?? []).toSorted((a, b) => Number(isStopped(a)) - Number(isStopped(b)) || a.name.localeCompare(b.name)),
);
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
    if (live.value.length <= 1) loadOnce();
  },
  { immediate: true },
);

const names = computed(() => new Set(live.value.map((c) => c.name)).size);
const showHost = computed(() => new Set(live.value.map((c) => c.hostLabel)).size > 1);

const rows = computed(() => [
  ...live.value.map((c) => ({
    id: c.id,
    label: names.value < live.value.length ? c.id.slice(0, 12) : c.name,
    title: c.isSwarm ? c.swarmId : c.name,
    state: c.state,
    health: c.health,
    icon: c.icon,
    detail: showHost.value ? `${imageTag(c.image)} · ${c.hostLabel}` : imageTag(c.image),
    since: lastTransition(c),
  })),
  // Removed ones, newest first: their logs open read-only.
  ...past.value.slice(0, shown.value).map((r) => ({
    id: r.id,
    // With one name in the menu its id tells it apart, as under a name in the left nav.
    label: names.value > 1 ? baseContainerName(r.name) : r.id.slice(0, 12),
    title: r.name,
    state: "deleted" as const,
    health: undefined,
    icon: iconSlugForImage(r.image),
    detail: imageTag(r.image),
    since: new Date(r.removedAt),
  })),
]);
</script>
