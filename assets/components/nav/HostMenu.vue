<template>
  <NavHeader
    :title="$t('label.hosts')"
    :back="selectedHost ? $t('label.hosts') : undefined"
    @back="setHost(null)"
    :filterable="!!selectedHost"
    v-model:filter="query"
  >
    <template #title v-if="selectedHost">
      <HostIcon :type="selectedHost.type" class="text-base-content/50 size-4 shrink-0" />
      <span dir="auto" class="truncate text-[0.9375rem] font-medium">{{ selectedHost.name }}</span>
    </template>

    <template #actions>
      <NavMergeLink v-if="selectedHost" :to="{ name: '/host/[id]', params: { id: selectedHost.id } }" />
      <NavOverflow>
        <button type="button" class="nav-menu-item" @click="toggleShowAllContainers()">
          <mdi:check class="size-4 shrink-0" v-if="showAllContainers" />
          <span class="size-4 shrink-0" v-else></span>
          {{ $t("label.show-all-containers") }}
        </button>
        <button type="button" class="nav-menu-item" v-if="hasCollapsible && !filtering" @click="collapseAll()">
          <mdi:unfold-more-horizontal class="size-4 shrink-0 opacity-60" v-if="allCollapsed" />
          <mdi:unfold-less-horizontal class="size-4 shrink-0 opacity-60" v-else />
          {{ allCollapsed ? $t("label.expand-all") : $t("label.collapse-all") }}
        </button>
      </NavOverflow>
    </template>
  </NavHeader>

  <SlideTransition :slide-right="!!selectedHost">
    <template #left>
      <ul class="space-y-px">
        <template v-if="!hasHostGroups">
          <HostNavItem
            v-for="host in orderedHosts.flat"
            :key="host.id"
            :host="host"
            :pinned="pinnedHosts.has(hostPinKey(host.id))"
            @update:pinned="setPinned(hostPinKey(host.id), $event)"
            @click="setHost(host.id)"
          />
        </template>

        <template v-else v-for="[groupName, groupHosts] in groupedHostEntries" :key="groupName || '__ungrouped__'">
          <NavGroup
            v-if="groupName"
            :label="groupName"
            :count="groupHosts.length"
            :icon="pinnedHosts.has(groupPinKey(groupName)) ? Pin : Folder"
            :open="!collapsedHostGroups.has(groupName)"
            @update:open="setCollapsed(collapsedHostGroups, groupName, $event)"
          >
            <template #actions>
              <NavPinButton
                :pinned="pinnedHosts.has(groupPinKey(groupName))"
                @update:pinned="setPinned(groupPinKey(groupName), $event)"
              />
              <NavMergeLink :to="{ name: '/host-group/[name]', params: { name: groupName } }" />
            </template>
            <HostNavItem
              v-for="host in groupHosts"
              :key="host.id"
              :host="host"
              :pinned="pinnedHosts.has(hostPinKey(host.id))"
              @update:pinned="setPinned(hostPinKey(host.id), $event)"
              @click="setHost(host.id)"
            />
          </NavGroup>

          <template v-else>
            <HostNavItem
              v-for="host in groupHosts"
              :key="host.id"
              :host="host"
              :pinned="pinnedHosts.has(hostPinKey(host.id))"
              @update:pinned="setPinned(hostPinKey(host.id), $event)"
              @click="setHost(host.id)"
            />
          </template>
        </template>

        <NavItem v-if="canAddHost" class="text-base-content/60" @click="addHostModal?.open()">
          <template #icon><mdi:plus class="size-4" /></template>
          {{ $t("setup.hosts.add") }}
        </NavItem>
      </ul>
      <AddHostModal v-if="canAddHost" ref="addHostModal" />
    </template>

    <template #right>
      <ul class="containers space-y-1">
        <NavGroup
          v-for="{ key, label, containers, icon } in visibleMenuItems"
          :key="key"
          :label="label.startsWith('label.') ? $t(label) : label"
          :count="nameCount(containers)"
          :icon="icon"
          :open="isOpen(key, !collapsedGroups.has(key))"
          @update:open="setOpen(key, $event, (open) => setCollapsed(collapsedGroups, key, open))"
        >
          <template #actions v-if="liveIds(containers)">
            <NavMergeLink :to="{ name: '/merged/[ids]', params: { ids: liveIds(containers) } }" />
          </template>

          <template v-for="entry in shownRows(key, containers)" :key="entry.kind === 'fold' ? entry.id : entry.item.id">
            <!-- Past the first few removed names of a group, one row stands for the rest. -->
            <NavItem
              v-if="entry.kind === 'fold'"
              :label="$t('removed-container.more', { count: entry.count })"
              class="text-base-content/40"
              data-testid="removed-more"
              @click="expandedRemoved.add(key)"
            >
              <template #icon>
                <mdi:trash-can-outline class="size-4" />
              </template>
            </NavItem>
            <template v-else>
              <!-- Removed lately: a muted row, the newest copy of its name, opening what Cloud kept. -->
              <NavItem
                v-if="entry.kind === 'removed'"
                :to="{ name: '/container/[id]', params: { id: entry.item.id } }"
                :label="entry.item.name"
                :title="`${entry.item.name} · ${removedAgo(entry.item)}`"
                class="text-base-content/40"
                :class="{ 'keep-actions': entry.copies.length > 0 }"
                data-testid="removed-row"
              >
                <template #icon>
                  <ContainerIcon state="deleted" :slug="iconSlugForImage(entry.item.image)" class="size-5" />
                </template>
                <template #trailing v-if="!entry.copies.length && cloudAvailable">
                  <mdi:cloud-outline class="size-3.5" :title="$t('removed-container.in-cloud')" />
                </template>
                <!-- In #actions, a sibling of the link: a button can't nest in it. -->
                <template #actions v-if="entry.copies.length">
                  <RemovedCopiesToggle
                    :count="entry.copies.length"
                    :removed="entry.copies.every(isRemoved)"
                    :expanded="isExpanded(key, entry)"
                    @toggle="toggleExpanded(key, entry)"
                  />
                </template>
              </NavItem>
              <Popup v-else>
                <NavItem
                  :to="containerStore.appRoute(entry.item)"
                  :label="entry.item.name"
                  :title="entry.item.name"
                  :class="[
                    entry.item.state,
                    {
                      'highlight-new': entry.item.isNew,
                      'is-merged': isMerged && isStreaming(entry.item.id),
                      'is-active': historyId === entry.item.id,
                      'keep-actions': entry.copies.length > 0,
                    },
                  ]"
                  @click.alt.stop.prevent="pinnedStore.pinContainer(entry.item)"
                  @animationend="entry.item.isNew = false"
                >
                  <template #icon>
                    <svg-spinners:ring-resize v-if="entry.item.isNew" class="text-secondary size-4" />
                    <ContainerIcon
                      v-else
                      :state="entry.item.state"
                      :health="entry.item.health"
                      :slug="entry.item.icon"
                      class="size-5"
                    />
                  </template>
                  <!-- The tint alone reads as "selected"; the arrows say why several rows
                     are selected at once, and the clock that the row is open at a past
                     moment rather than live. The history route is a sibling of the live
                     one, so router-link never marks the row active on its own. -->
                  <template #trailing v-if="historyId === entry.item.id">
                    <mdi:history class="size-3.5" />
                  </template>
                  <template #trailing v-else-if="isMerged && isStreaming(entry.item.id)">
                    <ph:arrows-merge class="size-3.5" />
                  </template>
                  <!-- Its removed copies, which a redeploy left behind. -->
                  <template #actions v-if="entry.copies.length">
                    <RemovedCopiesToggle
                      :count="entry.copies.length"
                      :removed="entry.copies.every(isRemoved)"
                      :expanded="isExpanded(key, entry)"
                      @toggle="toggleExpanded(key, entry)"
                    />
                  </template>
                </NavItem>
                <template #content>
                  <ContainerPopup :container="entry.item" />
                </template>
              </Popup>
              <!-- The other copies of the name, indented under it once opened. -->
              <template v-if="isExpanded(key, entry)">
                <NavItem
                  v-for="copy in entry.copies"
                  :key="copy.id"
                  :to="{ name: '/container/[id]', params: { id: copy.id } }"
                  :label="copy.id.slice(0, 12)"
                  :title="isRemoved(copy) ? `${copy.name} · ${removedAgo(copy)}` : `${copy.name} · ${copy.state}`"
                  class="text-base-content/40 ms-4 font-mono text-xs"
                  data-testid="removed-copy"
                >
                  <template #icon>
                    <mdi:trash-can-outline v-if="isRemoved(copy)" class="size-3.5" />
                    <ContainerIcon v-else :state="copy.state" :slug="copy.icon" class="size-3.5" />
                  </template>
                </NavItem>
              </template>
            </template>
          </template>
        </NavGroup>
      </ul>
      <p class="text-base-content/40 px-2 py-1 text-sm" v-if="filtering && visibleMenuItems.length === 0">
        {{ $t("label.no-matches") }}
      </p>
    </template>
  </SlideTransition>
</template>

<script lang="ts" setup>
import { Container } from "@/models/Container";
import type { RemovedContainer } from "@/types/generated/container";
import type { NameRow } from "@/composable/containers/removedHistory";
import { sessionHost, pinnedHosts } from "@/composable/app/storage";
import { orderHosts, hostPinKey, groupPinKey } from "@/composable/nav/hostOrder";
import { useStreamedContainers } from "@/composable/containers/streamedContainers";
import { showAllContainers, groupContainers } from "@/stores/settings";
import { useCloudSearchHandoff } from "@/composable/cloud/cloudLogSearch";

import Pin from "~icons/ph/map-pin-simple";
import Stack from "~icons/ph/stack";
import Folder from "~icons/ph/folders";
import Containers from "~icons/octicon/container-24";

const containerStore = useContainerStore();
const { visibleContainers, removedContainers } = storeToRefs(containerStore);

const pinnedStore = usePinnedLogsStore();

const { isStreaming, isMerged, ids: streamedIds } = useStreamedContainers();

const { hosts } = useHosts();

// Adding a host is a setup write, so the row only shows to someone who could
// save one. The server decides that when it renders the page.
const canAddHost = !!config.canAddHosts;
const addHostModal = useTemplateRef<{ open: () => void }>("addHostModal");

const setHost = (host: string | null) => (sessionHost.value = host);

const selectedHost = computed(() => (sessionHost.value ? hosts.value[sessionHost.value] : undefined));

const hasHostGroups = computed(() => Object.values(hosts.value).some((h) => h.group));

const orderedHosts = computed(() => orderHosts(Object.values(hosts.value), pinnedHosts.value));
const groupedHostEntries = computed(() => orderedHosts.value.groups);

const setPinned = (key: string, pinned: boolean) => {
  if (pinned) pinnedHosts.value.add(key);
  else pinnedHosts.value.delete(key);
};

const collapsedGroups = useProfileStorage("collapsedGroups", new Set<string>());
const collapsedHostGroups = useProfileStorage("collapsedHostGroups", new Set<string>());

// Takes the set itself rather than its ref: the template hands over the unwrapped
// (still reactive) value, and both call sites mutate the same object either way.
const setCollapsed = (collapsed: Set<string>, key: string, open: boolean) => {
  if (open) {
    collapsed.delete(key);
  } else {
    collapsed.add(key);
  }
};

const hasCollapsible = computed(
  () => menuItems.value.length > 0 || groupedHostEntries.value.some(([groupName]) => groupName),
);

const allCollapsed = computed(() => {
  const containerGroups = menuItems.value;
  const hostGroups = groupedHostEntries.value.filter(([groupName]) => groupName);
  if (containerGroups.length === 0 && hostGroups.length === 0) return false;
  return (
    containerGroups.every(({ key }) => collapsedGroups.value.has(key)) &&
    hostGroups.every(([groupName]) => collapsedHostGroups.value.has(groupName))
  );
});

const collapseAll = () => {
  if (allCollapsed.value) {
    menuItems.value.forEach(({ key }) => collapsedGroups.value.delete(key));
    groupedHostEntries.value.forEach(([groupName]) => {
      if (groupName) collapsedHostGroups.value.delete(groupName);
    });
  } else {
    menuItems.value.forEach(({ key }) => collapsedGroups.value.add(key));
    groupedHostEntries.value.forEach(([groupName]) => {
      if (groupName) collapsedHostGroups.value.add(groupName);
    });
  }
  if (document.activeElement instanceof HTMLElement) {
    document.activeElement.blur();
  }
};

const debouncedPinnedContainers = debouncedRef(pinnedContainers, 200);
const sortedContainers = computed(() =>
  visibleContainers.value.filter((c) => c.host === sessionHost.value).sort(sorter),
);

const sorter = (a: Container, b: Container) => {
  if (a.state === "running" && b.state !== "running") {
    return -1;
  } else if (a.state !== "running" && b.state === "running") {
    return 1;
  } else {
    return a.name.localeCompare(b.name);
  }
};

const { query, active: filtering, filterGroups, isOpen, setOpen } = useListFilter();

type Row = Container | RemovedContainer;
const isRemoved = (row: Row): row is RemovedContainer => !(row instanceof Container);

// One row per name: removed copies fold under the live container of that name, or
// under their newest copy. Removed names past the first few fold into one row.
const REMOVED_SHOWN = 5;
type Entry = NameRow<Container> | { kind: "fold"; id: string; count: number };
const expandedRemoved = reactive(new Set<string>());
const expandedNames = reactive(new Set<string>());
const nameKey = (group: string, entry: NameRow<Container>) => `${group}/${baseContainerName(entry.item.name)}`;
const isExpanded = (group: string, entry: NameRow<Container>) =>
  entry.copies.length > 0 && expandedNames.has(nameKey(group, entry));
function toggleExpanded(group: string, entry: NameRow<Container>) {
  const name = nameKey(group, entry);
  if (expandedNames.has(name)) expandedNames.delete(name);
  else expandedNames.add(name);
}
function shownRows(group: string, rows: Row[]): Entry[] {
  const {
    rows: live,
    shown,
    all,
    folded,
  } = groupByName(rows.filter((r) => !isRemoved(r)) as Container[], rows.filter(isRemoved), REMOVED_SHOWN);
  if (!folded || expandedRemoved.has(group)) return [...live, ...all];
  return [...live, ...shown, { kind: "fold", id: `fold:${group}`, count: folded }];
}

// Past this Dozzle's own day, what Cloud remembers of the host's removed containers:
// those whose name has what is typed in the filter, or the newest while stopped ones
// are shown.
// shortcut: one page of 50, newest first across every host (the query names no host); add a host filter if a multi-host sidebar comes up short.
const debouncedFilter = refDebounced(query, 250);
const history = useRemovedHistory(() => {
  if (!sessionHost.value) return undefined;
  if (debouncedFilter.value.trim()) return { q: debouncedFilter.value.trim() };
  return showAllContainers.value ? {} : undefined;
}, 50);
const removedRows = computed(() => mergeRemoved(removedContainers.value, history.items.value));
// A group counts the rows it shows, folded copies not included.
function nameCount(rows: Row[]) {
  const named = groupByName(rows.filter((r) => !isRemoved(r)) as Container[], rows.filter(isRemoved), Infinity);
  return named.rows.length + named.all.length;
}
// Removed rows can't be merged; a group of only removed ones gets no merge link.
const liveIds = (rows: Row[]) => rows.flatMap((r) => (isRemoved(r) ? [] : [r.id])).join(",");

const menuItems = computed(() => {
  const namespaced: Record<string, Row[]> = {};
  const pinned: Row[] = [];
  const singular: Row[] = [];

  for (const item of sortedContainers.value) {
    const namespace = item.namespace;
    if (debouncedPinnedContainers.value && isContainerPinned(debouncedPinnedContainers.value, item)) {
      pinned.push(item);
    } else if (namespace) {
      namespaced[namespace] ||= [];
      namespaced[namespace].push(item);
    } else {
      singular.push(item);
    }
  }

  // Shown with stopped containers, since the toggle already means "not just what runs",
  // and to a filter, which is someone looking for it. Appended after the live rows, so
  // each group lists what runs, then what stopped, then what went.
  if (showAllContainers.value || filtering.value) {
    // A pinned name keeps its removed copies with it, under the pinned row.
    const pinnedNames = new Set(pinned.map((c) => baseContainerName(c.name)));
    for (const item of removedRows.value) {
      if (item.host !== sessionHost.value) continue;
      const namespace = item.group;
      if (pinnedNames.has(baseContainerName(item.name))) {
        pinned.push(item);
      } else if (namespace) {
        namespaced[namespace] ||= [];
        namespaced[namespace].push(item);
      } else {
        singular.push(item);
      }
    }
  }

  const items = [];
  if (pinned.length) {
    items.push({ key: "label.pinned", label: "label.pinned", containers: pinned, icon: Pin });
  }
  for (const [label, containers] of Object.entries(namespaced).sort(([a], [b]) => a.localeCompare(b))) {
    const shouldGroup =
      groupContainers.value === "always" || (groupContainers.value === "at-least-2" && containers.length > 1);

    if (shouldGroup) {
      items.push({ key: label, label, containers, icon: Stack });
    } else {
      for (const container of containers) {
        singular.push(container);
      }
    }
  }

  singular.sort(
    (a, b) =>
      Number(isRemoved(a)) - Number(isRemoved(b)) || (isRemoved(a) ? 0 : sorter(a as Container, b as Container)),
  );

  if (singular.length) {
    items.push({
      // One key whatever the label says, so flipping "show all" keeps it open or closed.
      key: "label.running-containers",
      label: showAllContainers.value || filtering.value ? "label.all-containers" : "label.running-containers",
      containers: singular,
      icon: Containers,
    });
  }

  return items;
});

const { available: cloudAvailable } = useCloudSearchHandoff();
const { t } = useI18n();
function removedAgo(item: RemovedContainer) {
  relativeTimeTick.value;
  const time = toRelativeTime(new Date(item.removedAt), locale.value === "" ? undefined : locale.value, "narrow");
  return t(item.fromCloud ? "removed-container.last-log" : "removed-container.removed-at", { time });
}

// Built-in buckets (pinned, running) are labelled by a locale key, not a name
// anyone would type, so only a compose project's own name can match a whole group.
const visibleMenuItems = computed(() =>
  filterGroups(
    menuItems.value,
    ({ label }) => (label.startsWith("label.") ? undefined : label),
    ({ containers }) => containers,
    (container) => container.name,
    (item, containers) => ({ ...item, containers }),
  ),
);

const route = useRoute();
const containerRoutes = ["/container/[id]", "/container/[id].time.[datetime]"];

const historyId = computed(() =>
  route.name === "/container/[id].time.[datetime]" ? (route.params as { id: string }).id : undefined,
);

// Opening an app shows a host it runs on, unless the one shown already does. Once per
// address: an update replaces the containers and must not pull the sidebar back.
watch(
  () => (route.name === "/app/[...path]" && streamedIds.value.length ? route.path : undefined),
  (path) => {
    if (!path) return;
    const on = streamedIds.value.map((id) => containerStore.findContainerById(id)?.host);
    if (on[0] && !on.includes(sessionHost.value ?? "")) setHost(on[0]);
  },
  { immediate: true },
);

watch(
  [() => route.name, () => (route.params as { id?: string }).id],
  ([name, id]) => {
    if (containerRoutes.includes(name as string) && id) {
      const container =
        containerStore.findContainerById(id as string) ?? containerStore.removedById(ref(id as string)).value;
      if (container) {
        setHost(container.host);
      }
    }
  },
  { immediate: true },
);

const toggleShowAllContainers = () => (showAllContainers.value = !showAllContainers.value);
</script>

<style scoped>
@reference "@/main.css";

.containers :deep(.exited) {
  @apply opacity-60;
}

.containers :deep(.deleted) {
  @apply hidden;
}

/* The copies toggle always shows and is wider than the row actions NavItem makes room for. */
.containers :deep(.nav-item.has-actions.keep-actions) {
  @apply pr-13;
}

.containers :deep(.highlight-new) {
  animation: highlight-fade 3s ease-out;
}

@keyframes highlight-fade {
  from {
    background-color: oklch(from var(--color-secondary) l c h / 0.25);
  }
  to {
    background-color: transparent;
  }
}
</style>
