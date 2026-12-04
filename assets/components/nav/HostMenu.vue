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
          <material-symbols-light:expand-all class="size-4 shrink-0 opacity-60" v-if="allCollapsed" />
          <material-symbols-light:collapse-all class="size-4 shrink-0 opacity-60" v-else />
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
          v-for="{ label, containers, icon } in visibleMenuItems"
          :key="label"
          :label="label.startsWith('label.') ? $t(label) : label"
          :count="containers.length"
          :icon="icon"
          :open="isOpen(label, !collapsedGroups.has(label))"
          @update:open="setOpen(label, $event, (open) => setCollapsed(collapsedGroups, label, open))"
        >
          <template #actions v-if="liveIds(containers)">
            <NavMergeLink :to="{ name: '/merged/[ids]', params: { ids: liveIds(containers) } }" />
          </template>

          <template v-for="item in containers" :key="item.id">
            <!-- Removed lately: a muted row in its own group, opening what Cloud kept. -->
            <NavItem
              v-if="isRemoved(item)"
              :to="{ name: '/container/[id]', params: { id: item.id } }"
              :label="item.name"
              :title="`${item.name} · ${removedAgo(item)}`"
              class="text-base-content/40"
              data-testid="removed-row"
            >
              <template #icon>
                <ContainerIcon state="deleted" :slug="iconSlugForImage(item.image)" class="size-5" />
              </template>
              <template #trailing v-if="cloudAvailable">
                <mdi:cloud-outline class="size-3.5" :title="$t('removed-container.in-cloud')" />
              </template>
            </NavItem>
            <Popup v-else>
              <NavItem
                :to="{ name: '/container/[id]', params: { id: item.id } }"
                :label="item.name"
                :title="item.name"
                :class="[
                  item.state,
                  {
                    'highlight-new': item.isNew,
                    'is-merged': isMerged && isStreaming(item.id),
                    'is-active': historyId === item.id,
                  },
                ]"
                @click.alt.stop.prevent="pinnedStore.pinContainer(item)"
                @animationend="item.isNew = false"
              >
                <template #icon>
                  <svg-spinners:ring-resize v-if="item.isNew" class="text-secondary size-4" />
                  <ContainerIcon v-else :state="item.state" :health="item.health" :slug="item.icon" class="size-5" />
                </template>
                <!-- The tint alone reads as "selected"; the arrows say why several rows
                   are selected at once, and the clock that the row is open at a past
                   moment rather than live. The history route is a sibling of the live
                   one, so router-link never marks the row active on its own. -->
                <template #trailing v-if="historyId === item.id">
                  <mdi:history class="size-3.5" />
                </template>
                <template #trailing v-else-if="isMerged && isStreaming(item.id)">
                  <ph:arrows-merge class="size-3.5" />
                </template>
              </NavItem>
              <template #content>
                <ContainerPopup :container="item" />
              </template>
            </Popup>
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

const { isStreaming, isMerged } = useStreamedContainers();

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
    containerGroups.every(({ label }) => collapsedGroups.value.has(label)) &&
    hostGroups.every(([groupName]) => collapsedHostGroups.value.has(groupName))
  );
});

const collapseAll = () => {
  if (allCollapsed.value) {
    menuItems.value.forEach(({ label }) => collapsedGroups.value.delete(label));
    groupedHostEntries.value.forEach(([groupName]) => {
      if (groupName) collapsedHostGroups.value.delete(groupName);
    });
  } else {
    menuItems.value.forEach(({ label }) => collapsedGroups.value.add(label));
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

type Row = Container | RemovedContainer;
const isRemoved = (row: Row): row is RemovedContainer => !(row instanceof Container);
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

  // Shown with stopped containers only: the toggle already means "not just what runs".
  // Appended after the live rows, so each group lists what runs, then what stopped, then what went.
  if (showAllContainers.value) {
    for (const item of removedContainers.value) {
      // A running container took its place: its title menu lists it instead.
      if (item.host !== sessionHost.value || item.replaced) continue;
      const namespace = item.group;
      if (namespace) {
        namespaced[namespace] ||= [];
        namespaced[namespace].push(item);
      } else {
        singular.push(item);
      }
    }
  }

  const items = [];
  if (pinned.length) {
    items.push({ label: "label.pinned", containers: pinned, icon: Pin });
  }
  for (const [label, containers] of Object.entries(namespaced).sort(([a], [b]) => a.localeCompare(b))) {
    const shouldGroup =
      groupContainers.value === "always" || (groupContainers.value === "at-least-2" && containers.length > 1);

    if (shouldGroup) {
      items.push({ label, containers, icon: Stack });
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
      label: showAllContainers.value ? "label.all-containers" : "label.running-containers",
      containers: singular,
      icon: Containers,
    });
  }

  return items;
});

const { query, active: filtering, filterGroups, isOpen, setOpen } = useListFilter();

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

watch(
  [() => route.name, () => (route.params as { id?: string }).id],
  ([name, id]) => {
    if (containerRoutes.includes(name as string) && id) {
      const container =
        containerStore.findContainerById(id as string) ?? containerStore.removedContainers.find((c) => c.id === id);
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
