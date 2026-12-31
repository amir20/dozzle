<template>
  <ul class="rounded-box border-base-content/10 bg-base-100 divide-base-content/10 divide-y overflow-hidden border">
    <li v-for="item in shown" :key="item.key" data-testid="attention">
      <component
        :is="item.kind === 'disk' ? 'div' : RouterLink"
        v-bind="item.kind === 'disk' ? {} : { to: appHref(item.app.path), class: 'hover:bg-base-200/60' }"
        class="flex min-h-11 items-center gap-3 px-4 py-2.5 transition-colors"
      >
        <mdi:alert-circle-outline class="size-4 shrink-0" :class="colorOf(item)" />
        <span class="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-3">
          <span class="max-w-full truncate font-medium">{{
            item.kind === "disk" ? item.host.name : appLabel(item.app)
          }}</span>
          <span class="text-base-content/70 text-sm">{{ textOf(item) }}</span>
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
        v-for="finding in item.kind === 'disk' ? [] : item.findings"
        :key="finding.id"
        type="button"
        class="hover:bg-base-200/60 -mt-2 flex w-full items-start gap-2 ps-11 pe-4 pt-1 pb-3 text-start text-sm transition-colors"
        data-testid="finding"
        @click="showFinding(finding)"
      >
        <mdi:cloud-outline class="text-info mt-0.5 size-4 shrink-0" />
        <span class="wrap-anywhere" :class="{ 'text-base-content/60': finding.locked }">{{
          finding.locked ? $t("cloud-findings.locked") : finding.headline
        }}</span>
      </button>
      <!-- One offer on the page, and only until it is hidden. Without a crash to ask about it shows nothing. -->
      <div
        v-if="askAbout && item.key === askAbout.key"
        class="-mt-1 hidden items-center justify-between ps-11 pe-2 pb-1 has-data-[testid=ask-crash]:flex"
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
import { appHref } from "@/models/appKey";
import { appLabel, troubleText } from "@/models/appStatus";
import { openFinding, type CloudFinding, type FindingSeverity } from "@/composable/cloud/cloudFindings";
import type { HomeAttention } from "@/composable/containers/homeFindings";

const { items } = defineProps<{ items: HomeAttention[] }>();

const { t } = useI18n();
const { hosts } = useHosts();
const multiHost = computed(() => Object.keys(hosts.value).length > 1);

const FIRST = 5;
const all = ref(false);
const shown = computed(() => (all.value ? items : items.slice(0, FIRST)));

const { linked, canLink } = useCloudSurface();
type TroubledApp = Extract<HomeAttention, { kind: "app" }>;
const askAbout = computed(() =>
  linked.value || !canLink.value || dismissedHomeAsk.value
    ? undefined
    : shown.value.find((item): item is TroubledApp => item.kind === "app" && item.trouble === "failed"),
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
    const has = (severity: FindingSeverity) => item.findings.some((f) => f.severity === severity);
    return has("high") ? "text-red" : has("medium") ? "text-orange" : "text-base-content/50";
  }
  return item.kind === "app" && item.trouble === "restarting" ? "text-orange" : "text-red";
}

function textOf(item: HomeAttention) {
  if (item.kind === "finding") return t("label.found-in-logs");
  if (item.kind === "app") return troubleText(t, item, item.app);
  const text = t("app-trouble.disk", { percent: item.percent });
  return item.drive ? `${text} · ${item.drive}` : text;
}
</script>
