<template>
  <div class="rounded-box border-base-content/10 bg-base-100 overflow-hidden border">
    <div
      class="border-base-content/10 flex flex-row items-center gap-3 border-b px-3 py-2"
      v-if="Object.keys(hosts).length > 1 || isMobile"
    >
      <div v-if="Object.keys(hosts).length > 1" class="min-w-0 flex-1">
        <div role="tablist" class="tabs tabs-box tabs-xs" v-if="Object.keys(hosts).length < 4">
          <input
            type="radio"
            name="host"
            role="tab"
            class="tab"
            aria-label="Show All"
            v-model="selectedHost"
            :value="null"
          />
          <input
            type="radio"
            name="host"
            role="tab"
            class="tab"
            :aria-label="host.name"
            v-for="host in hosts"
            :value="host.id"
            :key="host.id"
            v-model="selectedHost"
          />
        </div>

        <DropdownMenu
          class="btn-xs md:btn-sm"
          v-model="selectedHost"
          :options="[
            { label: 'Show All', value: null },
            ...Object.values(hosts).map((host) => ({ label: host.name, value: host.id })),
          ]"
          v-else
        />
      </div>
      <div class="text-base-content/50 flex flex-1 items-center justify-end gap-2 text-xs">
        <div class="flex items-center gap-1 md:hidden">
          {{ $t("label.sort-by") }}
          <DropdownMenu class="btn-xs" plain v-model="mobileSortField" :options="sortOptions" />
          <button
            class="btn btn-square btn-ghost btn-xs"
            @click="direction *= -1"
            :aria-label="$t('label.sort-direction')"
          >
            <mdi:arrow-up :class="direction > 0 ? '' : 'rotate-180'" />
          </button>
        </div>
      </div>
    </div>
    <div class="overflow-x-auto">
      <table class="table-md table">
        <thead class="max-md:hidden">
          <tr :data-direction="direction > 0 ? 'asc' : 'desc'">
            <th
              v-for="(value, key) in fields"
              :key="key"
              @click.prevent="sort(key)"
              :class="[
                value.customClass,
                { 'selected-sort': key === sortField, 'max-lg:hidden': key === 'created' && days.size },
              ]"
              v-show="isVisible(key)"
            >
              <a class="inline-flex cursor-pointer gap-1.5 text-xs font-medium tracking-wide uppercase">
                <span class="whitespace-nowrap">{{ $t(headerLabel(value)) }}</span>
                <mdi:cloud-outline v-if="value.cloud" class="text-info size-4" />
                <span class="h-4" data-icon>
                  <mdi:arrow-up />
                </span>
              </a>
            </th>
          </tr>
        </thead>
        <tbody>
          <template v-if="!ready">
            <tr v-for="i in skeletonRows" :key="`skeleton-${i}`" role="status" class="animate-pulse">
              <td v-if="isVisible('name')" class="w-full max-w-0">
                <div class="flex items-center gap-2">
                  <div class="bg-base-content/50 size-6 shrink-0 rounded-full opacity-50"></div>
                  <div class="bg-base-content/50 h-3 w-40 max-w-full rounded-full opacity-50"></div>
                  <span class="sr-only">Loading...</span>
                </div>
              </td>
              <td v-if="isVisible('host')">
                <div class="bg-base-content/50 h-3 w-20 rounded-full opacity-50"></div>
              </td>
              <td v-if="isVisible('created')">
                <div class="bg-base-content/50 h-3 w-24 rounded-full opacity-50"></div>
              </td>
              <td v-if="isVisible('uptime')">
                <div class="bg-base-content/50 h-3 w-24 rounded-full opacity-50"></div>
              </td>
              <td v-if="isVisible('memday')">
                <div class="bg-base-content/50 h-3 w-full rounded-full opacity-50"></div>
              </td>
              <td v-if="isVisible('cpu')">
                <div class="bg-base-content/50 h-3 w-full rounded-full opacity-50"></div>
              </td>
              <td v-if="isVisible('mem')">
                <div class="bg-base-content/50 h-3 w-full rounded-full opacity-50"></div>
              </td>
              <td v-if="isVisible('net')" class="max-xl:hidden">
                <div class="bg-base-content/50 h-3 w-16 rounded-full opacity-50"></div>
              </td>
              <td v-if="isVisible('diskio')" class="max-xl:hidden">
                <div class="bg-base-content/50 h-3 w-16 rounded-full opacity-50"></div>
              </td>
              <td v-if="isVisible('disk')" class="max-xl:hidden">
                <div class="bg-base-content/50 h-3 w-12 rounded-full opacity-50"></div>
              </td>
            </tr>
          </template>
          <tr
            v-else
            v-for="{ app, lead, trouble, count, name, host, where } in paginated"
            :key="statsOf(app).id"
            v-memo="[
              statsOf(app).id,
              statsOf(app).state,
              lead.id,
              lead.state,
              lead.health,
              lead.customGroup,
              lead.image,
              app.path,
              troubleText(t, { trouble, lead, count }, app),
              name,
              host,
              where,
              diskBreakdown(app),
              alertedCopy(app),
              days.get(app.key),
              statMode,
              average,
              hiddenColumns,
              isMobile,
              multiHost,
              showAppIcons,
              dismissedLinkHint,
              showUpdates && app.copies.find(hasUpdate)?.id,
            ]"
            class="hover:bg-base-200/60"
          >
            <td v-if="isVisible('name')" class="w-full max-w-0 max-md:relative">
              <div class="flex items-center gap-2 max-md:items-start">
                <ContainerIcon :state="lead.state" :health="lead.health" :slug="lead.icon" class="size-6" />
                <div class="min-w-0 flex-1">
                  <div class="flex items-center gap-2 max-md:h-6">
                    <!-- On a phone the whole row opens the app; the marks after the link stay on top of it. -->
                    <router-link
                      class="flex min-w-0 flex-1 items-baseline gap-1.5 font-medium max-md:text-base max-md:after:absolute max-md:after:inset-0"
                      :to="appHref(app.path)"
                      :title="name"
                    >
                      <span class="truncate">{{ name }}</span>
                      <span v-if="app.copies.length > 1" class="text-base-content/50 text-xs font-normal tabular-nums"
                        >×{{ app.copies.length }}</span
                      >
                    </router-link>
                    <AlertDot :container-id="alertedCopy(app)" />
                    <ContainerUpdateDot v-if="showUpdates" :container="app.copies.find(hasUpdate) ?? lead" />
                    <ContainerLink class="relative" :container="lead" />
                    <ContainerLinkHint v-if="!isMobile" :container="lead" />
                    <RelativeTime
                      v-if="isMobile"
                      :date="lead.created"
                      narrow
                      class="text-base-content/50 shrink-0 text-xs"
                    />
                  </div>
                  <!-- The image rides on the muted line under the name rather than in a
                       column of its own: the table has no width to spare. Phones leave
                       it out, the row there is already full. What is wrong comes first, and an
                       image left with no room wraps out of sight. -->
                  <div
                    v-if="trouble || where || lead.customGroup || (!isMobile && lead.image)"
                    class="text-base-content/50 flex h-4 flex-wrap items-center overflow-hidden text-xs"
                  >
                    <span
                      v-if="trouble"
                      class="detail text-base-content/80 inline-flex min-w-0 items-center font-medium"
                      :title="troubleText(t, { trouble, lead, count }, app)"
                      data-testid="trouble"
                    >
                      <mdi:alert-circle-outline
                        class="me-1 size-3.5 shrink-0"
                        :class="trouble === 'restarting' ? 'text-orange' : 'text-red'"
                      /><span class="truncate">{{ troubleText(t, { trouble, lead, count }, app) }}</span>
                    </span>
                    <span v-if="where" class="detail min-w-0 truncate" data-testid="where">{{ where }}</span>
                    <span v-if="lead.customGroup" class="detail min-w-0 truncate">{{ lead.customGroup }}</span>
                    <span
                      v-if="!isMobile && lead.image"
                      class="detail min-w-0 flex-[1_1_5rem] truncate font-mono"
                      :title="lead.image"
                      >{{ shortImageRef(lead.image)
                      }}<span
                        v-if="lead.imageVersion"
                        class="text-base-content/35 ms-1"
                        :title="
                          $t('toolbar.image-version', {
                            image: shortImageRef(lead.image),
                            version: lead.imageVersion,
                          })
                        "
                        >({{ lead.imageVersion }})</span
                      ></span
                    >
                  </div>
                  <!-- The host card's meter strip at row size: two halves spanning the
                       row, so the bars are long enough to read at a glance. -->
                  <div
                    v-if="isMobile && statsOf(app).state === 'running'"
                    class="bg-base-content/5.5 divide-base-content/10 mt-1.5 grid grid-cols-2 divide-x rounded-lg"
                  >
                    <ContainerStatCell :container="statsOf(app)" type="cpu" :host="hosts[lead.host]" :mode="statMode" />
                    <ContainerStatCell :container="statsOf(app)" type="mem" :host="hosts[lead.host]" :mode="statMode" />
                  </div>
                  <div v-if="isMobile && days.has(app.key)" class="mt-1.5 flex items-center gap-2 px-2.5">
                    <mdi:cloud-outline class="text-base-content/40 size-3.5 shrink-0" />
                    <MemoryDayLine :day="days.get(app.key)!" />
                    <span class="text-base-content/50 min-w-11 text-end text-xs">{{
                      $t("cloud-rail.window-24h")
                    }}</span>
                  </div>
                </div>
              </div>
            </td>
            <td v-if="isVisible('host')" class="text-base-content/70" :title="hostNames(app).join(', ')">{{ host }}</td>
            <!-- On a narrow screen the day of memory takes its place, or the names would have none. -->
            <td v-if="isVisible('created')" class="text-base-content/70" :class="{ 'max-lg:hidden': days.size }">
              <RelativeTime :date="lead.created" />
            </td>
            <td v-if="isVisible('uptime')" class="text-base-content/70">
              <ContainerUptime :container="lead" />
            </td>
            <td v-if="isVisible('memday')">
              <MemoryDayLine v-if="days.has(app.key)" :day="days.get(app.key)!" />
              <span v-else class="text-base-content/40">&ndash;</span>
            </td>
            <td v-if="isVisible('cpu')">
              <ContainerStatCell
                :container="statsOf(app)"
                type="cpu"
                :host="hosts[lead.host]"
                :mode="statMode"
                :average="average"
              />
            </td>
            <td v-if="isVisible('mem')">
              <ContainerStatCell
                :container="statsOf(app)"
                type="mem"
                :host="hosts[lead.host]"
                :mode="statMode"
                :average="average"
              />
            </td>
            <td v-if="isVisible('net')" class="max-xl:hidden">
              <ContainerRateCell :container="statsOf(app)" type="net" :average="average" />
            </td>
            <td v-if="isVisible('diskio')" class="max-xl:hidden">
              <ContainerRateCell :container="statsOf(app)" type="disk" :average="average" />
            </td>
            <td
              v-if="isVisible('disk')"
              class="text-base-content/70 font-mono whitespace-nowrap max-xl:hidden"
              :title="diskBreakdown(app)"
            >
              <template v-if="diskOf(app).total !== undefined">{{
                formatBytes(diskOf(app).total!, { decimals: 1 })
              }}</template>
              <span v-else class="text-base-content/40">&ndash;</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <div
      v-if="updatedToday && (isMobile || isVisible('memday'))"
      class="border-base-content/10 text-base-content/50 flex items-center gap-2 border-t px-4 py-2 text-xs"
      data-testid="updated-legend"
    >
      <span class="border-base-content h-4 border-s-2 border-dashed"></span>
      {{ $t("label.app-updated") }}
    </div>
    <div
      class="border-base-content/10 flex flex-row flex-wrap items-center gap-3 border-t px-3 py-2"
      v-if="ready && (isPaginated || apps.length > pageSizes[0])"
    >
      <div class="text-base-content/50 flex items-center gap-1 text-xs" v-show="apps.length > pageSizes[0]">
        {{ $t("label.per-page") }}

        <DropdownMenu
          class="btn-xs"
          v-model="perPage"
          :options="pageSizes.map((i) => ({ label: i.toLocaleString(), value: i }))"
        />
      </div>
      <nav class="join ms-auto" v-if="isPaginated && totalPages <= 15">
        <input
          class="btn btn-square btn-sm join-item"
          type="radio"
          v-model="currentPage"
          :aria-label="`${i}`"
          :value="i"
          v-for="i in totalPages"
        />
      </nav>
      <DropdownMenu
        v-else-if="isPaginated"
        class="btn-xs ms-auto"
        v-model="currentPage"
        :options="Array.from({ length: totalPages }, (_, i) => ({ label: `${i + 1}`, value: i + 1 }))"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { Container, diskRate, networkRate, uptime } from "@/models/Container";
import { appHref, type App } from "@/models/appKey";
import { appLabel, appStatus, troubleText, type AppStatus } from "@/models/appStatus";
import { showAppIcons } from "@/stores/settings";
import { toRefs } from "@vueuse/core";

const { t } = useI18n();
const { hosts } = useHosts();
const multiHost = computed(() => Object.keys(hosts.value).length > 1);
// k8s reads network and disk from the kubelets, which only answer once RBAC grants
// nodes/stats. Both come from the same read, so a measured layer stands for both.
const hasKubeletStats = computed(
  () => config.mode !== "k8s" || apps.some((app) => app.copies.some((c) => c.sizeRw !== undefined)),
);
const selectedHost = ref(null);
// Same gate as the dashboard's updates button: without actions there is
// nothing a mark on the row could lead to.
const showUpdates = updatesVisible();
const { hasUpdate } = useImageUpdates();

interface Row extends AppStatus {
  app: App;
  name: string;
  host: string;
  // what tells it from another app of the same name, when there is one
  where: string;
}

const fields: Record<
  string,
  {
    label: string;
    mobileLabel?: string;
    // the header without "Avg.", for when the moving average is switched off
    rawLabel?: string;
    sortFunc: (a: Row, b: Row) => number;
    mobileVisible: boolean;
    customClass?: string;
    // comes from Dozzle Cloud
    cloud?: boolean;
    // what the table starts on, but no column: the mark under the name already shows it
    sortOnly?: boolean;
  }
> = {
  name: {
    label: "label.name",
    sortFunc: (a, b) => (a.name.localeCompare(b.name) || a.app.key.localeCompare(b.app.key)) * direction.value,
    mobileVisible: true,
  },
  host: {
    label: "label.host",
    sortFunc: (a, b) => a.host.localeCompare(b.host) * direction.value,
    mobileVisible: false,
    customClass: "w-1",
  },
  state: {
    label: "label.status",
    // in trouble first, then running, then stopped, the newest first in each
    sortFunc: (a, b) => (standing(a) - standing(b) || +b.lead.created - +a.lead.created) * direction.value,
    mobileVisible: false,
    sortOnly: true,
  },
  created: {
    label: "label.created",
    sortFunc: (a, b) => (+a.lead.created - +b.lead.created) * direction.value,
    mobileVisible: false,
    customClass: "w-1",
  },
  uptime: {
    label: "label.uptime",
    sortFunc: (a, b) => (uptimeOrder(a.lead) - uptimeOrder(b.lead)) * direction.value,
    mobileVisible: false,
    customClass: "w-1",
  },
  memday: {
    label: "label.memory-day",
    // by how much it grew over the day
    sortFunc: (a, b) => (growth(a.app) - growth(b.app)) * direction.value,
    mobileVisible: false,
    customClass: "min-w-36 max-lg:min-w-28",
    cloud: true,
  },
  cpu: {
    label: "label.avg-cpu",
    mobileLabel: "label.cpu",
    rawLabel: "label.cpu",
    sortFunc: (a, b) => (cpuOf(statsOf(a.app)) - cpuOf(statsOf(b.app))) * direction.value,
    mobileVisible: false,
    customClass: "min-w-48 max-lg:min-w-32 max-md:min-w-0",
  },
  mem: {
    label: "label.avg-mem",
    mobileLabel: "label.mem",
    rawLabel: "label.mem",
    sortFunc: (a, b) => (memOf(statsOf(a.app)) - memOf(statsOf(b.app))) * direction.value,
    mobileVisible: false,
    customClass: "min-w-48 max-lg:min-w-32 max-md:min-w-0",
  },
  net: {
    label: "label.network",
    sortFunc: (a, b) => (netTotal(statsOf(a.app)) - netTotal(statsOf(b.app))) * direction.value,
    mobileVisible: false,
    customClass: "w-1 max-xl:hidden",
  },
  diskio: {
    label: "label.disk-io",
    sortFunc: (a, b) => (diskIoTotal(statsOf(a.app)) - diskIoTotal(statsOf(b.app))) * direction.value,
    mobileVisible: false,
    customClass: "w-1 max-xl:hidden",
  },
  disk: {
    label: "label.disk",
    // not measured yet sorts below an empty layer
    sortFunc: (a, b) => ((diskOf(a.app).total ?? -1) - (diskOf(b.app).total ?? -1)) * direction.value,
    mobileVisible: false,
    customClass: "w-1 max-xl:hidden",
  },
};

const standing = ({ app, trouble }: Row) => (trouble ? 0 : statsOf(app).state === "running" ? 1 : 2);
// stopped or not yet measured sorts below an idle container
const netTotal = (container: Container) => {
  const rate = networkRate(container, average.value);
  return rate ? rate.rx + rate.tx : -1;
};
const diskIoTotal = (container: Container) => {
  const rate = diskRate(container, average.value);
  return rate ? rate.read + rate.write : -1;
};
const cpuOf = (container: Container) => (average.value ? container.movingAverage : container.stat).cpu;
const memOf = (container: Container) => (average.value ? container.movingAverage : container.stat).memoryUsage;
// Longest up first when descending; anything not up sorts below every running container.
const uptimeOrder = (container: Container) => {
  const status = uptime(container);
  return status?.state === "up" || status?.state === "paused" ? Date.now() - status.since.getTime() : -1;
};

const { apps } = defineProps<{
  apps: App[];
}>();
const statsOf = useAppStats(() => apps);
const days = useMemoryDays(() => apps);
const growth = (app: App) => {
  const usage = days.value.get(app.key)?.usage.filter((bytes) => bytes !== null);
  return usage ? usage.at(-1)! - usage[0] : -Number.MAX_VALUE;
};
const updatedToday = computed(() => paginated.value.some(({ app }) => days.value.get(app.key)?.updates.length));

const statMode = defineModel<"chart" | "progress">("statMode", { default: "chart" });
const hiddenColumns = defineModel<string[]>("hiddenColumns", { default: () => [] });
const average = defineModel<boolean>("average", { default: true });

const { ready } = storeToRefs(useContainerStore());
type keys = keyof typeof fields;

const perPage = useStorage("DOZZLE_TABLE_PAGE_SIZE", 15);
const pageSizes = [15, 30, 50, 100];

const storage = useStorage<{ column: keys; direction: 1 | -1 }>("DOZZLE_TABLE_APPS_SORT", {
  column: "state" as keys,
  direction: 1 as 1 | -1,
});
const { column: sortField, direction } = toRefs<typeof storage.value>(storage);
const counter = useInterval(10000);

const hostNames = (app: App) => [...new Set(app.copies.map((c) => c.hostLabel ?? ""))];
const rows = computed<Row[]>(() => {
  const sameName = new Map<string, number>();
  for (const { name } of apps) sameName.set(name, (sameName.get(name) ?? 0) + 1);
  return apps.map((app) => {
    const name = appLabel(app);
    const names = hostNames(app);
    const host = names.length > 1 ? t("label.host-count", names.length) : names[0];
    // The key without where it runs, the name and the kind of a workload: a project, stack or namespace.
    const project = app.key
      .split("/")
      .slice(1, -1)
      .join("/")
      .replace(/~[^/]+/, "");
    const where =
      sameName.get(app.name) === 1
        ? ""
        : [
            multiHost.value && !isVisible("host") && host,
            !name.includes(project) && project !== app.copies[0].customGroup && project,
          ]
            .filter(Boolean)
            .join(" · ");
    return { app, name, host, where, ...appStatus(app) };
  });
});
const filteredRows = computed(() =>
  rows.value.filter(({ app }) => selectedHost.value === null || app.copies.some((c) => c.host === selectedHost.value)),
);
// Only the order waits for the next count: a row itself always shows its app as it is now.
const order = computedWithControl(
  () => [filteredRows.value.length, sortField.value, direction.value, average.value, counter.value],
  () => {
    const sorted = [...filteredRows.value].sort((a, b) => fields[sortField.value].sortFunc(a, b));
    return new Map(sorted.map(({ app }, i) => [app.key, i]));
  },
);
const sortedRows = computed(() => {
  const at = ({ app }: Row) => order.value.get(app.key) ?? order.value.size;
  return [...filteredRows.value].sort((a, b) => at(a) - at(b));
});

const skeletonRows = computed(() => Math.min(perPage.value, 5));
const totalPages = computed(() => Math.ceil(sortedRows.value.length / perPage.value));
const isPaginated = computed(() => totalPages.value > 1);
const currentPage = ref(1);
watch([perPage, selectedHost], () => (currentPage.value = 1));
watch(totalPages, (pages) => {
  if (currentPage.value > pages) currentPage.value = Math.max(1, pages);
});
const paginated = computed(() => {
  const start = (currentPage.value - 1) * perPage.value;
  const end = start + perPage.value;

  return sortedRows.value.slice(start, end);
});

const sortOptions = computed(() =>
  Object.entries(fields)
    .filter(([key]) => key !== "host" || multiHost.value)
    .filter(([key]) => !isKubeletOnly(key) || hasKubeletStats.value)
    .filter(([key]) => key !== "memday" || days.value.size)
    .map(([key, value]) => ({ label: t(value.mobileLabel ?? value.label), value: key })),
);

const mobileSortField = computed({
  get: () => sortField.value,
  set: (field: keys) => {
    if (field !== sortField.value) sort(field);
  },
});

const { byContainer } = useRecentAlerts();
const alertedCopy = ({ copies }: App) => (copies.find((c) => byContainer.value.has(c.id)) ?? copies[0]).id;

// Copies often share a volume, which is on the disk once.
function diskOf({ copies }: App) {
  const layers = copies.flatMap((c) => c.sizeRw ?? []);
  const layer = layers.length ? layers.reduce((a, b) => a + b) : undefined;
  const volumes = [...new Map(copies.flatMap((c) => c.volumes.map((v) => [`${c.host}/${v.name}`, v]))).values()];
  const total = layer === undefined && !volumes.length ? undefined : volumes.reduce((a, v) => a + v.size, layer ?? 0);
  return { layer, volumes, total };
}

// one line per part of the total, for the cell's native tooltip
function diskBreakdown(app: App) {
  const { layer, volumes } = diskOf(app);
  if (volumes.length === 0) return undefined;
  const size = (bytes: number) => formatBytes(bytes, { decimals: 1 });
  const lines = [t("tooltip.disk-layer", { size: layer === undefined ? "–" : size(layer) })];
  for (const v of volumes) {
    lines.push(
      v.links > 1
        ? t("tooltip.disk-volume-shared", { name: v.name, size: size(v.size), count: v.links })
        : `${v.name}: ${size(v.size)}`,
    );
  }
  return lines.join("\n");
}

function sort(field: keys) {
  if (sortField.value === field && direction.value === -1) {
    // A third click lets go of the column, as status has no header to go back to.
    sortField.value = "state";
    direction.value = 1;
  } else if (sortField.value === field) {
    direction.value = -1;
  } else {
    sortField.value = field;
    direction.value = 1;
  }
}
const isKubeletOnly = (field: string) => field === "disk" || field === "diskio" || field === "net";

// Whether the column exists here at all, before anyone has hidden it.
function isAvailable(field: keys) {
  if (fields[field].sortOnly) return false;
  // one host means every row would say the same thing
  if (field === "host" && !multiHost.value) return false;
  if (isKubeletOnly(field) && !hasKubeletStats.value) return false;
  if (field === "memday" && !days.value.size) return false;
  return true;
}

function isVisible(field: keys) {
  if (!isAvailable(field)) return false;
  if (isMobile.value) return fields[field].mobileVisible;
  return field === "name" || !hiddenColumns.value.includes(field);
}

function headerLabel(field: (typeof fields)[keys]) {
  if (isMobile.value && field.mobileLabel) return field.mobileLabel;
  return !average.value && field.rawLabel ? field.rawLabel : field.label;
}

// What the column picker lists: everything that could show here, less the name.
const pickableColumns = computed(() =>
  (Object.keys(fields) as keys[])
    .filter((key) => key !== "name" && isAvailable(key))
    .map((key) => ({ key, label: headerLabel(fields[key]) })),
);
defineExpose({ pickableColumns });
</script>

<style scoped>
@reference "@/main.css";

[data-icon] {
  display: none;
  transition: transform 0.2s ease-in-out;
  [data-direction="desc"] & {
    transform: rotate(180deg);
  }
}

thead tr {
  @apply bg-base-200/40;
}

th {
  @apply text-base-content/50 border-base-content/10 border-b;
  &.selected-sort {
    @apply text-base-content/80;
    [data-icon] {
      display: inline-block;
    }
  }
}

tbody tr {
  @apply transition-colors;
  &:not(:last-child) {
    @apply border-base-content/[0.06] border-b;
  }
}

tbody td {
  white-space: nowrap;
}

.detail:not(:first-child)::before {
  content: "·";
  @apply text-base-content/30 mx-1;
}

a {
  @apply hover:text-primary;
}
</style>
