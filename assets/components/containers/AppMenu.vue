<template>
  <Popover
    v-if="live.length > 1 || past.some((r) => r.id !== current)"
    class="max-w-full min-w-0"
    sheet
    panel-class="rounded-box bg-base-100 border-base-content/20 w-max min-w-64 border p-2 shadow-sm"
    @open="opened"
  >
    <template #trigger><slot :menu="true"></slot></template>
    <!-- Drawn like the app's group in the left nav: the same rows, icons and order. -->
    <ul class="menu-rows space-y-px font-sans">
      <!-- The app's one log, which is what its page shows; the rest narrow it to a single container. -->
      <NavItem
        v-if="app"
        :to="app.group?.href ?? appHref(app.path)"
        :label="$t('label.all-containers')"
        active-class=""
        :class="{ 'is-active': !current }"
        data-testid="app-all"
      >
        <template #icon><component :is="app.group?.icon ?? ContainerMark" class="size-4" /></template>
        <template #trailing v-if="app.copies.length > 1">
          <span class="text-base-content/50 text-xs tabular-nums">{{ app.copies.length }}</span>
        </template>
      </NavItem>
      <li>
        <ul class="border-base-content/10 space-y-px" :class="{ 'ms-4 border-s ps-1': app }">
          <template v-for="row in rows" :key="row.id">
            <NavItem
              :to="{ name: '/container/[id]', params: { id: row.id } }"
              :label="row.label"
              :title="row.title"
              active-class=""
              :class="{
                'is-active': row.id === current,
                'text-base-content/40': row.state === 'deleted',
                'text-base-content/40!': row.copy?.hidden,
                'pr-9! pointer-coarse:pr-13!': row.copy,
                'pr-15! pointer-coarse:pr-24!': row.copy?.actions.length,
              }"
            >
              <template #icon>
                <ContainerIcon :state="row.state" :health="row.health" :slug="row.icon" class="size-5" />
              </template>
              <template #trailing>
                <!-- A phone has room for the name or for this next to the buttons. -->
                <span class="text-base-content/50 ps-4 text-xs" :class="{ 'max-sm:hidden': row.copy }">
                  {{ row.detail }} · <RelativeTime :date="row.since" />
                </span>
              </template>
              <!-- stop: the menu stays open for the next one. -->
              <template v-if="row.copy" #actions>
                <button
                  type="button"
                  class="nav-btn icon-btn aria-disabled:cursor-default aria-disabled:opacity-40 pointer-coarse:size-11"
                  :aria-disabled="row.copy.last"
                  :aria-pressed="!row.copy.hidden"
                  :aria-label="`${$t('log-details.toggle-field')}: ${row.label}`"
                  :title="row.copy.last ? $t('toolbar.last-copy') : $t('log-details.toggle-field')"
                  data-testid="copy-shown"
                  @click.stop="row.copy.last || toggle(row.id)"
                >
                  <mdi:eye-off-outline v-if="row.copy.hidden" class="size-4" />
                  <mdi:eye-outline v-else class="size-4" />
                </button>
                <button
                  v-if="row.copy.actions.length"
                  type="button"
                  class="nav-btn icon-btn pointer-coarse:size-11"
                  :aria-expanded="unfolded === row.id"
                  :aria-label="`${$t('label.more-options')}: ${row.label}`"
                  :title="$t('label.more-options')"
                  data-testid="copy-actions"
                  @click.stop="unfolded = unfolded === row.id ? undefined : row.id"
                >
                  <mdi:dots-vertical class="size-4" />
                </button>
              </template>
            </NavItem>
            <AppCopyActions
              v-if="row.copy && unfolded === row.id"
              :container="row.copy.container"
              :actions="row.copy.actions"
            />
          </template>
          <!-- stop: the menu stays open. -->
          <NavItem
            v-if="gone.length > shown"
            :label="$t('removed-container.older', { count: gone.length - shown })"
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
import { type Container, canRestart, isStopped, lastTransition, powerAction } from "@/models/Container";
import { type App, appHref, appKey } from "@/models/appKey";
import { imageTag } from "@/models/ContainerUpdate";
import { usePastContainers } from "@/composable/containers/pastContainers";
import ContainerMark from "~icons/octicon/container-24";
import type { BulkAction } from "@/composable/containers/bulkContainerActions";
import { appPageKey, copyName } from "@/composable/logs/appPage";

// `container` is the one a single container's page shows. Without it the page is the app's.
const { app, container } = defineProps<{ app?: App; container?: Container }>();

const PAGE = 5;
const shown = ref(PAGE);

const current = computed(() => container?.id);

// A removed container whose app is gone too still lists the others that ran under its name.
const { past, load } = usePastContainers(computed(() => app ?? { key: appKey(container!), all: [container!] }));

const live = computed(() => {
  // A page that held on to a container after it was removed has it here as well.
  const removed = new Set(past.value.map((r) => r.id));
  return (app?.all ?? [])
    .filter((c) => c.state !== "deleted" || !removed.has(c.id))
    .sort((a, b) => Number(isStopped(a)) - Number(isStopped(b)) || a.name.localeCompare(b.name));
});

// The copy whose actions show. Kept while the menu is closed, as its confirm is open then.
const unfolded = ref<string>();
function opened() {
  unfolded.value = undefined;
  loadPast();
}

async function loadPast() {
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
    shown.value = PAGE;
    // With one container, whether there is a menu at all depends on the answer.
    if (live.value.length <= 1) loadPast();
  },
  { immediate: true },
);

const names = computed(() => new Set(live.value.map((c) => c.name)).size);
const showHost = computed(() => new Set(live.value.map((c) => c.hostLabel)).size > 1);

// Only the page that shows several copies in one log has some to leave out.
const page = inject(appPageKey, undefined);
const copies = computed(() => (page && app && !container && app.copies.length > 1 ? app.copies : []));

function toggle(id: string) {
  const { hiddenIds, hiddenCopies } = page!;
  // From what is hidden now, which leaves out a choice that no longer applies.
  const hidden = copies.value.filter((c) => hiddenIds.value.has(c.id) !== (c.id === id));
  hiddenCopies.value = new Set(hidden.map((c) => copyName(app!, c)));
}

function actionsOf(c: Container): BulkAction[] {
  if (!actionsAllowedFor(c)) return [];
  // Kubernetes has no stop or start for one container, only restart.
  const power = config.mode === "k8s" ? undefined : powerAction(c);
  return [...(canRestart(c) && power !== "start" ? ["restart" as const] : []), ...(power ? [power] : [])];
}

function copyOf(c: Container) {
  if (!copies.value.includes(c)) return undefined;
  const hidden = page!.hiddenIds.value.has(c.id);
  const last = !hidden && copies.value.every((o) => o === c || page!.hiddenIds.value.has(o.id));
  return { container: c, hidden, last, actions: actionsOf(c) };
}

// Docker keeps listing the last tasks an update replaced in each slot of a Swarm service.
const isReplaced = (c: Container) => !!app && isStopped(c) && c.state !== "created" && !app.copies.includes(c);

const sameName = (c: Container) => live.value.filter((o) => o !== c && !isReplaced(o) && o.name === c.name);

// With one name in the menu its id tells a replaced one apart, as under a name in the left nav.
const pastLabel = (name: string, id: string) => (names.value > 1 ? name : id.slice(0, 12));

const rowOf = (c: Container) => {
  const replaced = isReplaced(c);
  const twins = app?.group || replaced ? [] : sameName(c);
  // A service that runs once on every node: a phone has no room for the host next to the name.
  const byHost = twins.length > 0 && twins.every((o) => o.host !== c.host);
  return {
    id: c.id,
    // Among several apps an id does not say whose container it is.
    label: byHost
      ? c.hostLabel
      : twins.length
        ? c.id.slice(0, 12)
        : replaced && !app?.group
          ? pastLabel(c.name, c.id)
          : c.name,
    title: c.isSwarm ? c.swarmId : c.name,
    state: c.state,
    health: c.health,
    icon: c.icon,
    detail: showHost.value && !byHost ? `${imageTag(c.image)} · ${c.hostLabel}` : imageTag(c.image),
    since: lastTransition(c),
    copy: copyOf(c),
  };
};

// What ran before, newest first: the replaced ones Docker still has, then the removed ones, whose logs open read-only.
const gone = computed(() => [
  ...live.value
    .filter(isReplaced)
    .map(rowOf)
    .sort((a, b) => b.since.getTime() - a.since.getTime()),
  ...past.value.map((r) => ({
    id: r.id,
    label: pastLabel(baseContainerName(r.name), r.id),
    title: r.name,
    state: "deleted" as const,
    health: undefined,
    icon: iconSlugForImage(r.image),
    detail: imageTag(r.image),
    since: new Date(r.removedAt),
    copy: undefined,
  })),
]);

const rows = computed(() => [
  ...live.value.filter((c) => !isReplaced(c)).map(rowOf),
  ...gone.value.slice(0, shown.value),
]);
</script>

<style scoped>
@reference "@/main.css";

@media (pointer: coarse) {
  .menu-rows :deep(.nav-item) {
    @apply h-11;
  }
}
</style>
