<template>
  <StepModal
    ref="modal"
    :title="$t('cloud-rail.title')"
    :steps="railSteps"
    @close="onClose"
    @select="(i) => (step = i + 1)"
  >
    <!-- ------------------------------------------------------------------
      Step 1 — what Cloud already does on its own.

      This screen exists to answer "I linked it, now what?" before the user
      asks. It never asks for anything; the only interactive element is the
      streaming toggle, and only when streaming is off.
    ------------------------------------------------------------------- -->
    <template v-if="step === 1">
      <template v-if="streamLogs">
        <span class="status-pill status-pill-success">
          <span class="size-1.5 rounded-full bg-current"></span>
          {{ $t("cloud.connected") }}
        </span>
        <h2 class="mt-3 text-2xl font-bold">{{ $t("cloud.welcome.watching-title") }}</h2>
        <p class="text-base-content/60 mt-1 text-sm">{{ $t("cloud.welcome.watching-body") }}</p>

        <ol class="mt-6">
          <li v-for="(beat, i) in timeline" :key="beat.when" class="flex gap-3">
            <div class="flex flex-col items-center">
              <span
                class="mt-1.5 size-2.5 shrink-0 rounded-full"
                :class="i === 0 ? 'bg-primary' : 'border-base-content/30 border-[1.5px]'"
              ></span>
              <span v-if="i < timeline.length - 1" class="bg-base-content/15 my-1 w-px flex-1"></span>
            </div>
            <div :class="i < timeline.length - 1 ? 'pb-3.5' : ''">
              <div class="text-base-content/60 font-mono text-xs font-semibold tracking-wider uppercase">
                {{ beat.when }}
              </div>
              <p class="mt-0.5 text-sm">{{ beat.what }}</p>
            </div>
          </li>
        </ol>
      </template>

      <template v-else>
        <span class="status-pill status-pill-warning">
          <span class="size-1.5 rounded-full bg-current"></span>
          {{ $t("cloud.welcome.scan-paused") }}
        </span>
        <h2 class="mt-3 text-2xl font-bold">{{ $t("cloud.welcome.paused-title") }}</h2>
        <p class="text-base-content/60 mt-1 text-sm">{{ $t("cloud.welcome.paused-body") }}</p>

        <!-- Severity rides on the icon; the panel stays neutral. -->
        <label class="border-base-content/15 bg-base-200/40 mt-6 flex items-center gap-3 rounded-lg border p-4">
          <span class="bg-warning/10 text-warning shrink-0 rounded-full p-2">
            <mdi:pause-circle-outline class="size-5" />
          </span>
          <span class="min-w-0 flex-1 text-sm">{{ $t("cloud.welcome.streaming-off") }}</span>
          <input
            type="checkbox"
            class="toggle toggle-primary toggle-sm shrink-0"
            :checked="streamLogs"
            :disabled="isSavingStreamLogs"
            @change="onStreamLogsChange(($event.target as HTMLInputElement).checked)"
          />
        </label>
      </template>

      <!--
        The privacy answer sits directly under the "Cloud watches your logs"
        headline on purpose. For a self-hosting audience that sentence raises
        the question, so this is where it gets answered.
      -->
      <div class="border-base-content/15 bg-base-200/40 mt-6 flex items-start gap-3 rounded-lg border p-4">
        <span class="bg-success/10 text-success shrink-0 rounded-full p-2">
          <mdi:shield-check-outline class="size-5" />
        </span>
        <p class="text-base-content/70 min-w-0 text-sm">
          {{ $t("cloud.welcome.privacy") }}
          <a :href="`${cloudUrl}/privacy`" target="_blank" rel="noreferrer noopener" class="link link-primary">
            {{ $t("cloud.welcome.privacy-link") }}
            <mdi:open-in-new class="inline size-3.5 align-[-0.1em] opacity-40" />
          </a>
        </p>
      </div>
    </template>

    <!-- ------------------------------------------------------------------
      Step 2 — the three push categories.

      Named exactly as AlertForm names its alert types (log / metric / event)
      so the vocabulary carries over to the Notifications page.
    ------------------------------------------------------------------- -->
    <template v-else-if="step === 2">
      <h2 class="text-2xl font-bold">{{ $t("cloud.welcome.push-title") }}</h2>
      <p class="text-base-content/60 mt-1 text-sm">{{ $t("cloud.welcome.push-body") }}</p>

      <div class="mt-6 space-y-2">
        <div
          v-for="category in categories"
          :key="category.id"
          class="rounded-lg border transition-colors"
          :class="category.enabled ? 'border-primary/45 bg-primary/6' : 'border-base-content/15 bg-base-200/40'"
        >
          <div class="flex items-start gap-3 p-4">
            <component :is="category.icon" class="text-base-content/70 mt-0.5 size-5 shrink-0" />
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-sm font-semibold">{{ category.label }}</span>
                <span v-if="category.recommended" class="status-pill status-pill-primary">
                  {{ $t("cloud.welcome.recommended") }}
                </span>
              </div>
              <p class="text-base-content/60 mt-0.5 text-sm">{{ category.description }}</p>
            </div>
            <input
              type="checkbox"
              class="toggle toggle-primary toggle-sm mt-0.5 shrink-0"
              :aria-label="category.label"
              v-model="category.enabled"
            />
          </div>

          <!--
            Always visible. These rows are what actually teach the category,
            so hiding them behind a disclosure defeats the point of the screen
            and buries rules people never discover.
          -->
          <div class="space-y-1.5 ps-12 pe-4 pt-0 pb-4">
            <label
              v-for="rule in category.rules"
              :key="rule.key"
              class="flex items-center gap-2 font-mono text-xs"
              :class="[
                category.enabled ? 'cursor-pointer' : 'cursor-not-allowed',
                rule.enabled && category.enabled ? '' : 'text-base-content/40',
              ]"
            >
              <input
                v-model="rule.enabled"
                type="checkbox"
                class="checkbox checkbox-primary checkbox-xs"
                :disabled="!category.enabled"
              />
              <span>{{ rule.label }}</span>
            </label>
            <p
              v-if="category.caution"
              class="border-base-content/20 text-base-content/60 mt-1 border-s-2 py-1 ps-2 text-xs leading-relaxed"
            >
              {{ category.caution }}
            </p>
          </div>
        </div>
      </div>

      <!-- Name the destination. Otherwise "nothing ever happens" just moves down a layer. -->
      <div
        class="border-base-content/15 bg-base-200/40 text-base-content/60 mt-4 flex flex-wrap items-center gap-2 rounded-lg border px-4 py-2.5 text-sm"
      >
        <span>{{ $t("cloud.welcome.alerts-go-to") }}</span>
        <span class="text-base-content font-mono">{{ destination }}</span>
        <a
          :href="`${cloudUrl}/settings`"
          target="_blank"
          rel="noreferrer noopener"
          class="link link-primary ms-auto whitespace-nowrap"
        >
          {{ $t("cloud.welcome.change") }}
          <mdi:open-in-new class="inline size-3.5 align-[-0.1em] opacity-40" />
        </a>
      </div>

      <!-- Paying users mostly have a chat channel; email-only trials rarely convert. -->
      <div
        class="border-base-content/15 bg-base-200/40 text-base-content/60 mt-2 flex flex-wrap items-center gap-2 rounded-lg border px-4 py-2.5 text-sm"
      >
        <mdi:chat-processing-outline class="size-4 shrink-0" />
        <span>{{ $t("cloud.welcome.chat-also") }}</span>
        <a :href="chatConnectHref" target="_blank" rel="noreferrer noopener" class="btn btn-sm ms-auto">
          {{ $t("cloud.welcome.chat-connect") }}
          <mdi:open-in-new class="size-3.5 opacity-40" />
        </a>
      </div>
    </template>

    <!-- ------------------------------------------------------------------
      Step 3 — where each kind of notification shows up.

      Every destination opens in a new tab so the user keeps the modal and
      their place in Dozzle.
    ------------------------------------------------------------------- -->
    <template v-else>
      <span class="status-pill status-pill-success">
        <span class="size-1.5 rounded-full bg-current"></span>
        {{ $t("cloud.welcome.ready") }}
      </span>
      <h2 class="mt-3 text-2xl font-bold">{{ $t("cloud.welcome.done-title") }}</h2>
      <p class="text-base-content/60 mt-1 text-sm">{{ $t("cloud.welcome.done-body") }}</p>

      <div class="border-base-content/15 bg-base-200/40 divide-base-content/10 mt-6 divide-y rounded-lg border">
        <div class="flex items-center gap-3 p-4">
          <span class="bg-base-content/10 text-base-content/70 shrink-0 rounded-full p-2">
            <mdi:clipboard-text-search-outline class="size-5" />
          </span>
          <div class="min-w-0 flex-1">
            <div class="text-sm font-semibold">{{ $t("cloud.welcome.where-findings") }}</div>
            <p class="text-base-content/60 mt-0.5 text-sm">
              {{ $t("cloud.welcome.where-findings-detail", { day: firstScanDay }) }}
            </p>
          </div>
          <a :href="findingsHref" target="_blank" rel="noreferrer noopener" class="btn btn-sm">
            {{ $t("cloud.welcome.open-findings") }}
            <mdi:open-in-new class="size-3.5 opacity-40" />
          </a>
        </div>

        <div class="flex items-center gap-3 p-4">
          <span class="bg-base-content/10 text-base-content/70 shrink-0 rounded-full p-2">
            <mdi:bell-ring-outline class="size-5" />
          </span>
          <div class="min-w-0 flex-1">
            <div class="text-sm font-semibold">{{ $t("cloud.welcome.where-alerts") }}</div>
            <p v-if="createdCount > 0" class="text-base-content/60 mt-0.5 text-sm">
              {{
                $t("cloud.welcome.where-alerts-detail", {
                  rules: $t("cloud.welcome.rule-plural", createdCount),
                  destination,
                })
              }}
            </p>
            <p v-else class="text-base-content/60 mt-0.5 text-sm">{{ $t("cloud.welcome.where-alerts-off") }}</p>
          </div>
          <button v-if="createdCount === 0" type="button" class="btn btn-sm" @click="step = 2">
            {{ $t("cloud.welcome.turn-on-short") }}
          </button>
        </div>

        <div class="flex items-center gap-3 p-4">
          <span class="bg-base-content/10 text-base-content/70 shrink-0 rounded-full p-2">
            <mdi:tune-variant class="size-5" />
          </span>
          <div class="min-w-0 flex-1">
            <div class="text-sm font-semibold">{{ $t("cloud.welcome.where-tuning") }}</div>
            <p class="text-base-content/60 mt-0.5 text-sm">{{ $t("cloud.welcome.where-tuning-detail") }}</p>
          </div>
          <a :href="notificationsHref" target="_blank" rel="noreferrer noopener" class="btn btn-sm">
            {{ $t("notifications.title") }}
            <mdi:open-in-new class="size-3.5 opacity-40" />
          </a>
        </div>
      </div>
    </template>

    <template #footer-end>
      <template v-if="step === 1">
        <button type="button" class="btn btn-primary btn-sm" @click="step = 2">
          {{ $t("cloud.welcome.next-alerts") }}
        </button>
      </template>
      <template v-else-if="step === 2">
        <button type="button" class="btn btn-sm" :disabled="creating" @click="step = 1">
          {{ $t("setup.back") }}
        </button>
        <!-- Declining sits beside turning them on, at the same size. -->
        <button v-if="activeRules.length > 0" type="button" class="btn btn-sm" :disabled="creating" @click="skipAlerts">
          {{ $t("cloud.welcome.skip-alerts") }}
        </button>
        <button type="button" class="btn btn-primary btn-sm" :disabled="creating" @click="createAlerts">
          <span v-if="creating" class="loading loading-spinner loading-xs"></span>
          {{
            activeRules.length === 0
              ? $t("cloud.welcome.continue-without")
              : $t("cloud.welcome.turn-on", activeRules.length)
          }}
        </button>
      </template>
      <button v-else type="button" class="btn btn-primary btn-sm" @click="close">
        {{ $t("cloud.welcome.done") }}
      </button>
    </template>
  </StepModal>
</template>

<script lang="ts" setup>
import MdiBellRingOutline from "~icons/mdi/bell-ring-outline";
import MdiChartLine from "~icons/mdi/chart-line";
import MdiTextBoxOutline from "~icons/mdi/text-box-outline";
import { BECAME_UNHEALTHY, EXITED_WITH_ERROR } from "@/composable/notifications/alertForm";
import type StepModal from "@/components/ui/StepModal.vue";
import type { StepModalState } from "@/components/ui/StepModal.vue";

const { t } = useI18n();
const router = useRouter();
const { showToast } = useToast();
const { cloudConfig, cloudStatus } = useCloudConfig();

const cloudUrl = config.cloudUrl;
const notificationsHref = withBase("/notifications");
// Tagged so Cloud's page views count the people who came from here.
const chatConnectHref = `${cloudUrl}/integrations/chat?from=dozzle_welcome`;
const findingsHref = `${cloudUrl}/findings?from=dozzle_welcome`;

const modal = useTemplateRef<InstanceType<typeof StepModal>>("modal");
const step = ref(1);
const creating = ref(false);
const createdCount = ref(0);
let usageReported = false;

const railSteps = computed(() => {
  const ids = ["watching", "alerts", "done"] as const;
  return ids.map((id, i) => {
    const n = i + 1;
    let state: StepModalState = n === step.value ? "current" : n < step.value ? "done" : "todo";
    // Passing the alerts step without turning any on reads as skipped, not done.
    if (id === "alerts" && step.value > 2 && createdCount.value === 0) state = "skipped";
    // Back only: jumping ahead would pass the alerts step without deciding on it.
    return { id, label: t(`cloud.welcome.steps.${id}`), state, selectable: n < step.value && !creating.value };
  });
});

type AlertKind = "event" | "metric" | "log";

interface StarterRule {
  key: string;
  kind: AlertKind;
  label: string;
  // Kept in English so the rule stays recognizable if the user switches locale.
  ruleName: string;
  expression: string;
  enabled: boolean;
  cooldown: number;
  sampleWindow: number;
}

interface Category {
  id: string;
  label: string;
  description: string;
  caution?: string;
  icon: Component;
  recommended: boolean;
  enabled: boolean;
  rules: StarterRule[];
}

// Metric rules re-fire at most hourly per container (Cooldown is clamped to
// [0, 3600] server-side, so this is the longest quiet period available).
const METRIC_COOLDOWN = 3600;

// SampleWindow is a count of stat samples, and Docker's stats stream emits
// roughly once a second, so this reads as seconds. The server clamps it to
// [1, 300] and fires only when >=80% of a full buffer matched — 300 is the
// longest "sustained" window the engine can express.
const SUSTAINED_WINDOW = 300;

// Disk usage does not oscillate, so a long window would only delay the first
// notification. 15 is the server-side default.
const DISK_WINDOW = 15;

function buildCategories(): Category[] {
  return [
    {
      id: "lifecycle",
      label: t("notifications.alert-form.event-alert"),
      description: t("cloud.welcome.lifecycle-desc"),
      icon: MdiBellRingOutline,
      recommended: true,
      enabled: true,
      rules: [
        {
          key: "exited",
          kind: "event",
          label: t("cloud.welcome.signals.exited"),
          ruleName: "Container exited with an error",
          // Ignore clean/graceful shutdowns: 0 (success), 130 (SIGINT), 143 (SIGTERM), 137 (SIGKILL).
          // These commonly fire on `docker stop`, Ctrl+C, and Watchtower update cycles, which are
          // not errors. Still alerts on genuine error exits (1, 2, 125, ...) and crash-loops.
          expression: EXITED_WITH_ERROR,
          enabled: true,
          cooldown: 0,
          sampleWindow: 0,
        },
        {
          key: "unhealthy",
          kind: "event",
          label: t("cloud.welcome.signals.unhealthy"),
          ruleName: "Container became unhealthy",
          expression: BECAME_UNHEALTHY,
          enabled: true,
          cooldown: 0,
          sampleWindow: 0,
        },
        {
          key: "oom",
          kind: "event",
          label: t("cloud.welcome.signals.oom"),
          ruleName: "Container killed (OOM)",
          expression: 'name == "oom"',
          enabled: true,
          cooldown: 0,
          sampleWindow: 0,
        },
        {
          key: "restart",
          kind: "event",
          label: t("cloud.welcome.signals.restart"),
          ruleName: "Container restarted",
          expression: 'name == "restart"',
          enabled: false,
          cooldown: 0,
          sampleWindow: 0,
        },
        {
          key: "updated",
          kind: "event",
          label: t("cloud.welcome.signals.updated"),
          ruleName: "Container updated",
          // Only updates Dozzle makes raise it, so it stays quiet unless updates are in use.
          expression: 'name == "update"',
          enabled: true,
          cooldown: 0,
          sampleWindow: 0,
        },
      ],
    },
    {
      id: "metrics",
      label: t("notifications.alert-form.metric-alert"),
      description: t("cloud.welcome.metrics-desc"),
      icon: MdiChartLine,
      recommended: false,
      enabled: true,
      rules: [
        {
          key: "cpu",
          kind: "metric",
          label: t("cloud.welcome.signals.cpu"),
          ruleName: "Sustained high CPU",
          // `cpu` is already normalized by core count server-side, so this is
          // overall load, not per-core.
          expression: "cpu >= 90",
          enabled: true,
          cooldown: METRIC_COOLDOWN,
          sampleWindow: SUSTAINED_WINDOW,
        },
        {
          key: "memory",
          kind: "metric",
          label: t("cloud.welcome.signals.memory"),
          ruleName: "Sustained high memory",
          // Percentage of the container's memory limit, or of host memory when
          // no limit is set.
          expression: "memory >= 90",
          enabled: true,
          cooldown: METRIC_COOLDOWN,
          sampleWindow: SUSTAINED_WINDOW,
        },
        {
          key: "disk",
          kind: "metric",
          label: t("cloud.welcome.signals.disk"),
          ruleName: "Volume running out of space",
          expression: "any(mounts, .usedPercent >= 85)",
          enabled: true,
          cooldown: METRIC_COOLDOWN,
          sampleWindow: DISK_WINDOW,
        },
        {
          // Off by default so it never double-fires with the percentage rule.
          // It is the better rule on large volumes, where 85% still leaves
          // hundreds of gigabytes free.
          key: "disk-free",
          kind: "metric",
          label: t("cloud.welcome.signals.disk-free"),
          ruleName: "Volume under 1 GB free",
          expression: "any(mounts, .availableBytes < 1073741824)",
          enabled: false,
          cooldown: METRIC_COOLDOWN,
          sampleWindow: DISK_WINDOW,
        },
      ],
    },
    {
      // Off by default. This is the category people assume they want and the
      // one most likely to make them mute everything, so opting in is deliberate.
      id: "logs",
      label: t("notifications.alert-form.log-alert"),
      description: t("cloud.welcome.logs-desc"),
      caution: t("cloud.welcome.logs-caution"),
      icon: MdiTextBoxOutline,
      recommended: false,
      enabled: false,
      rules: [
        {
          key: "fatal",
          kind: "log",
          label: t("cloud.welcome.signals.fatal"),
          ruleName: "Fatal log line",
          expression: 'level == "fatal"',
          enabled: true,
          cooldown: 0,
          sampleWindow: 0,
        },
        {
          key: "error",
          kind: "log",
          label: t("cloud.welcome.signals.error"),
          ruleName: "Error log line",
          expression: 'level == "error"',
          enabled: false,
          cooldown: 0,
          sampleWindow: 0,
        },
      ],
    },
  ];
}

const categories = ref<Category[]>(buildCategories());

const activeRules = computed(() =>
  categories.value.filter((c) => c.enabled).flatMap((c) => c.rules.filter((r) => r.enabled)),
);

const streamLogs = computed(() => cloudConfig.value?.streamLogs ?? true);
const destination = computed(() => cloudStatus.value?.user.email ?? t("cloud.welcome.your-cloud-account"));

const firstScanDay = computed(() => {
  const d = new Date();
  d.setDate(d.getDate() + 1);
  return d.toLocaleDateString(undefined, { weekday: "long" });
});

const timeline = computed(() => [
  { when: t("cloud.welcome.beat-now"), what: t("cloud.welcome.beat-now-detail") },
  {
    when: t("cloud.welcome.beat-tomorrow", { day: firstScanDay.value }),
    what: t("cloud.welcome.beat-tomorrow-detail"),
  },
  { when: t("cloud.welcome.beat-after"), what: t("cloud.welcome.beat-after-detail") },
]);

const isSavingStreamLogs = ref(false);

async function onStreamLogsChange(value: boolean) {
  if (!cloudConfig.value) return;
  isSavingStreamLogs.value = true;
  try {
    const res = await fetch(withBase("/api/cloud/config"), {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ streamLogs: value }),
    });
    if (res.ok) cloudConfig.value.streamLogs = value;
  } catch {
    // Leave the toggle as-is; the user can retry from Settings.
  } finally {
    isSavingStreamLogs.value = false;
  }
}

// The survey this modal used to open with has been retired. The same endpoint
// now records which categories were turned on, which is the drop-off signal
// worth having.
async function reportUsage(skipped: boolean) {
  if (usageReported) return;
  usageReported = true;
  try {
    await fetch(withBase("/api/cloud/feedback"), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        source: "welcome_modal",
        selectedOptions: categories.value.filter((c) => c.enabled).map((c) => c.id),
        skipped,
      }),
    });
  } catch {
    // Reporting failure should never block the user.
  }
}

let abortController: AbortController | null = null;

async function createAlerts() {
  if (creating.value) return;
  const chosen = activeRules.value;
  if (chosen.length === 0) {
    createdCount.value = 0;
    reportUsage(true);
    step.value = 3;
    return;
  }

  creating.value = true;
  abortController?.abort();
  abortController = new AbortController();
  const signal = abortController.signal;

  try {
    const dispatchersRes = await fetch(withBase("/api/notifications/dispatchers"), { signal });
    if (!dispatchersRes.ok) throw new Error("dispatchers fetch failed");
    const dispatchers: Array<{ id: number; type: string }> = await dispatchersRes.json();
    const cloud = dispatchers.find((d) => d.type === "cloud");
    if (!cloud) throw new Error("cloud dispatcher missing");

    // Fire rule POSTs in parallel. Partial failure is not cleaned up — if one
    // rejects, the earlier ones are already saved and the user lands on the
    // fallback toast path. Acceptable for a welcome modal; the user can edit
    // or delete rules from /notifications.
    await Promise.all(
      chosen.map((rule) =>
        fetch(withBase("/api/notifications/rules"), {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          signal,
          body: JSON.stringify({
            name: rule.ruleName,
            enabled: true,
            dispatcherId: cloud.id,
            containerExpression: "true",
            logExpression: rule.kind === "log" ? rule.expression : "",
            eventExpression: rule.kind === "event" ? rule.expression : "",
            metricExpression: rule.kind === "metric" ? rule.expression : "",
            cooldown: rule.cooldown,
            sampleWindow: rule.sampleWindow,
          }),
        }).then((res) => {
          if (!res.ok) throw new Error("rule POST failed");
        }),
      ),
    );

    createdCount.value = chosen.length;
    reportUsage(false);
    step.value = 3;
  } catch (err) {
    if ((err as Error)?.name === "AbortError") return;
    close();
    showToast({ type: "warning", message: t("notifications.default-alert-failed") }, { expire: 6000 });
    router.push({ path: "/notifications", query: { action: "create-alert" } });
  } finally {
    creating.value = false;
  }
}

function skipAlerts() {
  createdCount.value = 0;
  reportUsage(true);
  step.value = 3;
}

function open() {
  step.value = 1;
  creating.value = false;
  createdCount.value = 0;
  categories.value = buildCategories();
  usageReported = false;
  modal.value?.open();
  trackUsage("cloud.welcome");
}

function close() {
  modal.value?.close();
}

function onClose() {
  reportUsage(true);
}

onBeforeUnmount(() => {
  abortController?.abort();
});

// Opens itself, once per profile, when a link lands. Owned here rather than by a
// header icon so it opens wherever the app shell is, rail or no rail.
const cloudWelcomeShown = useProfileStorage("cloudWelcomeShown", false);
const { requested } = useCloudWelcome();

function showWelcome() {
  if (cloudWelcomeShown.value) return;
  cloudWelcomeShown.value = true;
  nextTick(open);
}

// Linked to get an answer: that comes first, on the container it is about. The welcome
// waits for the panel to close, so its starter alerts are still offered.
const { ask, askAboutLine, openPane } = useCloudChat();
const containerStore = useContainerStore();
const { panel } = useCloudRail();

const dropLinkedHash = () => history.replaceState(history.state, "", window.location.pathname + window.location.search);

async function answerFirst({ container, question, line }: LinkQuestion) {
  // The hash stays until the welcome shows, so a reload in the middle still gets it.
  const live = containerStore.findContainerById(container.id);
  const to = live
    ? { path: containerStore.appRoute(live) }
    : { name: "/container/[id]" as const, params: { id: container.id } };
  await router.push({ ...to, hash: "#cloudLinked" });
  if (line) askAboutLine(line);
  else openPane();
  const stop = watch(panel, (open) => {
    if (open) return;
    stop();
    // After the panel has slid out, and after the Escape that closed it: opened at
    // once, the same key press would close the welcome too.
    setTimeout(() => {
      dropLinkedHash();
      showWelcome();
    }, 300);
  });
  // Named here because the page's viewer has not published what it shows yet.
  ask(question, {
    kind: "container",
    target: container.id,
    containers: [container],
    hosts: [container.host],
    visibleAt: line?.timestamp ?? new Date().toISOString(),
    historical: false,
  });
}

// Handed over by the setup dialog once it closes. Immediate, because that may
// have closed before this component mounted.
watch(
  requested,
  (value) => {
    if (!value) return;
    requested.value = false;
    showWelcome();
  },
  { immediate: true },
);

onMounted(() => {
  if (window.location.hash === "#cloudLinkFailed") {
    dropLinkedHash();
    // What was typed is still worth finishing, with another try or another destination.
    const alert = takeLinkAlert();
    dropLinkAsk();
    if (alert) {
      // The form says that linking failed: its drawer would cover a toast.
      alertToFinish.value = { ...alert, linkFailed: true };
      router.push("/notifications");
    } else showCloudLinkFailed();
  }
  // Back from linking. When the setup dialog started the link it has already claimed the
  // return (and dropped the hash); the pending check keeps that explicit.
  if (window.location.hash === "#cloudLinked" && !cloudWelcomePending()) {
    dropLinkedHash();
    const asked = takeLinkQuestion();
    const alert = takeLinkAlert();
    // The welcome follows once the alert is saved.
    if (alert && router.currentRoute.value.name === "/notifications") alertToFinish.value = alert;
    else if (asked) answerFirst(asked);
    else showWelcome();
  }
});

defineExpose({ open });
</script>
