<template>
  <ul class="rounded-box border-base-content/10 bg-base-100 divide-base-content/10 divide-y overflow-hidden border">
    <li v-for="item in shown" :key="item.key" data-testid="attention">
      <component
        :is="item.kind === 'disk' ? 'div' : item.kind === 'finding' ? 'button' : RouterLink"
        v-bind="linkOf(item)"
        class="flex min-h-11 w-full items-center gap-3 px-4 py-2.5 text-start transition-colors"
      >
        <component
          :is="item.kind === 'finding' ? CloudIcon : AlertIcon"
          class="size-5 shrink-0"
          :class="colorOf(item)"
        />
        <span class="min-w-0 flex-1 md:flex md:items-baseline md:gap-3">
          <span class="block max-w-full truncate font-medium md:shrink-0">{{ nameOf(item) }}</span>
          <span class="text-base-content/60 flex min-w-0 gap-2 text-sm">
            <span class="truncate" :title="textOf(item)">{{ textOf(item) }}</span>
            <span v-if="item.kind === 'finding' && item.findings.length > 1" class="shrink-0 tabular-nums"
              >+{{ item.findings.length - 1 }}</span
            >
          </span>
        </span>
        <span v-if="item.kind !== 'disk'" class="text-base-content/50 flex shrink-0 items-baseline gap-3 text-xs">
          <span v-if="multiHost && item.lead.hostLabel" class="max-md:hidden">{{ item.lead.hostLabel }}</span>
          <RelativeTime
            v-if="item.kind === 'finding'"
            :date="new Date(Math.max(...item.findings.map((f) => f.lastSeenAt)) / 1e6)"
            :narrow="isMobile"
          />
          <RelativeTime v-else-if="item.trouble === 'failed'" :date="lastTransition(item.lead)" :narrow="isMobile" />
        </span>
      </component>
      <button
        v-if="item.kind === 'app' && item.findings?.length"
        type="button"
        class="hover:bg-base-200/60 text-base-content/60 -mt-2 flex w-full items-center gap-2 ps-12 pe-4 pt-1 pb-3 text-start text-sm transition-colors"
        data-testid="finding"
        @click="showFinding(item.findings[0])"
      >
        <mdi:cloud-outline class="text-info size-4 shrink-0" />
        <span class="truncate" :title="headlineOf(item.findings[0], item.app)">{{
          headlineOf(item.findings[0], item.app)
        }}</span>
        <span v-if="item.findings.length > 1" class="shrink-0 tabular-nums">+{{ item.findings.length - 1 }}</span>
      </button>
      <!-- One offer on the page, and only until it is hidden. Without a crash to ask about it shows nothing. -->
      <div
        v-if="askAbout && item.key === askAbout.key"
        class="-mt-1 hidden items-center justify-between ps-12 pe-2 pb-1 has-data-[testid=ask-crash]:flex"
      >
        <AskWhyCrashed :container="askAbout.lead" />
        <button
          type="button"
          class="btn btn-ghost btn-square btn-sm text-base-content/50"
          :aria-label="$t('hint.dismiss')"
          :title="$t('hint.dismiss')"
          data-testid="hide-ask"
          @click="hideAsk"
        >
          <mdi:close class="size-4" />
        </button>
      </div>
    </li>
    <li v-if="items.length > shown.length">
      <button type="button" class="hover:bg-base-200/60 min-h-11 w-full px-4 text-start text-sm" @click="all = true">
        {{ $t("toolbar.show-all") }}
      </button>
    </li>
  </ul>
</template>

<script lang="ts" setup>
import { RouterLink } from "vue-router";
import { lastTransition } from "@/models/Container";
import { appHref, type App } from "@/models/appKey";
import { appLabel, troubleText } from "@/models/appStatus";
import { openFinding, type CloudFinding } from "@/composable/cloud/cloudFindings";
import type { HomeAttention } from "@/composable/containers/homeFindings";
import AlertIcon from "~icons/mdi/alert-circle-outline";
import CloudIcon from "~icons/mdi/cloud-outline";

const { items } = defineProps<{ items: HomeAttention[] }>();

const { t } = useI18n();
const { hosts } = useHosts();
const multiHost = computed(() => Object.keys(hosts.value).length > 1);

const FIRST = 3;
const all = ref(false);
const shown = computed(() => (all.value ? items : items.slice(0, FIRST)));

const { linked, canLink } = useCloudSurface();
type TroubledApp = Extract<HomeAttention, { kind: "app" }>;
const askAbout = computed(() =>
  linked.value || !canLink.value || dismissedHomeAsk.value
    ? undefined
    : shown.value.find((item): item is TroubledApp => item.kind === "app" && item.trouble !== "unhealthy"),
);

function hideAsk() {
  dismissedHomeAsk.value = true;
}

const { openRail } = useCloudRail();
function showFinding({ id }: CloudFinding) {
  openFinding.value = id;
  openRail("findings");
}

function colorOf(item: HomeAttention) {
  if (item.kind === "finding") {
    const { severity } = item.findings[0];
    return severity === "high" ? "text-red" : severity === "medium" ? "text-orange" : "text-base-content/50";
  }
  return item.kind === "app" && item.trouble === "restarting" ? "text-orange" : "text-red";
}

const nameOf = (item: HomeAttention) => (item.kind === "disk" ? item.host.name : appLabel(item.app));

function linkOf(item: HomeAttention) {
  if (item.kind === "disk") return {};
  const hover = "hover:bg-base-200/60";
  return item.kind === "app"
    ? { to: appHref(item.app.path), class: hover }
    : { type: "button", class: hover, "data-testid": "finding", onClick: () => showFinding(item.findings[0]) };
}

// Many headlines start with the name, which the row already shows.
function headlineOf({ locked, headline }: CloudFinding, app: App) {
  if (locked) return t("cloud-findings.locked");
  const name = [appLabel(app), ...app.copies.map((c) => c.name)].find((n) => headline.startsWith(`${n} `));
  if (!name) return headline;
  const rest = headline.slice(name.length + 1);
  return rest.charAt(0).toUpperCase() + rest.slice(1);
}

function textOf(item: HomeAttention) {
  if (item.kind === "finding") return headlineOf(item.findings[0], item.app);
  if (item.kind === "app") return troubleText(t, item, item.app);
  const text = t("app-trouble.disk", { percent: item.percent });
  return item.drive ? `${text} · ${item.drive}` : text;
}
</script>
