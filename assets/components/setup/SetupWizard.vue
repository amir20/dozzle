<template>
  <StepModal
    ref="modal"
    :title="$t('setup.title')"
    :steps="railSteps"
    @close="onClose"
    @cancel="onCancel"
    @select="goTo"
  >
    <template v-if="status && currentId">
      <SetupLoginStep v-if="currentId === 'login'" ref="step" :status="status" :next-step="steps[index + 1]" />
      <SetupActionsStep v-else-if="currentId === 'actions'" ref="step" :status="status" />
      <SetupHostsStep v-else-if="currentId === 'hosts'" ref="step" :status="status" />
      <SetupCloudStep v-else-if="currentId === 'cloud'" ref="step" :next-step="steps[index + 1]" :link-failed />
      <SetupUpdateStep v-else-if="currentId === 'update'" ref="step" :status="status" />
      <SetupRestartStep
        v-else
        ref="step"
        :status="status"
        :anything-set="steps.some((id) => setupStepConfigured(id, status!) || completed.has(id))"
        :cloud-later="steps.includes('cloud') && !linked"
        @seen="setupSeen = true"
      />
    </template>
    <div v-else-if="loading" class="flex h-full items-center justify-center">
      <span class="loading loading-spinner loading-sm"></span>
    </div>
    <InlineNotice v-else type="error">{{ $t("setup.error.load") }}</InlineNotice>

    <template #footer-start>
      <button v-if="!isLast" type="button" class="btn btn-ghost btn-sm" :disabled="busy" @click="close">
        {{ $t("setup.finish-later") }}
      </button>
    </template>
    <template #footer-end>
      <button v-if="hasPrevious" type="button" class="btn btn-sm" :disabled="busy" @click="back">
        {{ $t("setup.back") }}
      </button>
      <button v-if="handle?.skipLabel" type="button" class="btn btn-sm" :disabled="busy" @click="advance(true)">
        {{ handle.skipLabel }}
      </button>
      <button
        v-if="handle"
        ref="nextButton"
        type="button"
        class="btn btn-sm"
        :class="{ 'btn-primary': !handle.nextPlain }"
        :disabled="handle.nextDisabled"
        @click="onNext"
      >
        <span v-if="handle.busy" class="loading loading-spinner loading-xs"></span>
        {{ handle.nextLabel }}
        <KeyShortcut char="&crarr;" :modifiers="['mod']" class="opacity-60" />
      </button>
      <button v-else-if="!status && !loading" type="button" class="btn btn-sm" @click="close">
        {{ $t("setup.close") }}
      </button>
    </template>
  </StepModal>
</template>

<script lang="ts" setup>
import type { SetupStepHandle, SetupStepId, SetupStepState } from "@/composable/setup/setup";
import type { UsageKey } from "@/composable/app/usage";
import type StepModal from "@/components/ui/StepModal.vue";

const { t } = useI18n();
const { status, loading, wizardOpen, fetchStatus } = useSetup();
const { linked, canLink } = useCloudSurface();
const { requestCloudWelcome } = useCloudWelcome();
const setupSeen = useProfileStorage("setupSeen", false);

const modal = useTemplateRef<InstanceType<typeof StepModal>>("modal");
const handle = useTemplateRef<SetupStepHandle>("step");

const steps = ref<SetupStepId[]>([]);
const index = ref(0);
const skipped = ref(new Set<SetupStepId>());
// Steps left through Next. The rail can jump anywhere, so being behind the current
// step no longer means a step was done.
const completed = ref(new Set<SetupStepId>());

const currentId = computed<SetupStepId | undefined>(() => steps.value[index.value]);
const busy = computed(() => !!handle.value?.busy);

// Auto-update is an action, so it follows the actions toggle. While that step is on
// screen it follows the unsaved switch, so flipping it greys the step in or out
// right away instead of after Next.
const actionsOn = computed(() => {
  if (currentId.value === "actions" && handle.value?.actionsDraft !== undefined) return handle.value.actionsDraft;
  return status.value ? setupToggles(status.value).enableActions : false;
});

function isDisabled(id: SetupStepId) {
  return id === "update" && !actionsOn.value;
}

// The next usable step in a direction, skipping greyed-out ones.
function neighbor(from: number, dir: 1 | -1): number {
  let i = from + dir;
  while (steps.value[i] && isDisabled(steps.value[i])) i += dir;
  return steps.value[i] ? i : -1;
}

const isLast = computed(() => steps.value.length > 0 && neighbor(index.value, 1) < 0);
const hasPrevious = computed(() => neighbor(index.value, -1) >= 0);

function stateOf(id: SetupStepId, i: number): SetupStepState {
  if (i === index.value) return "current";
  if (isDisabled(id)) return "disabled";
  if (id === "login" && status.value && setupLoginConfigured(status.value)) return "done";
  if (skipped.value.has(id)) return "skipped";
  return completed.value.has(id) ? "done" : "todo";
}

const notes: Partial<Record<SetupStepId, string>> = {
  login: "setup.steps.login-note",
  hosts: "setup.steps.hosts-note",
  cloud: "setup.steps.cloud-note",
};

const railSteps = computed(() =>
  steps.value.map((id, i) => ({
    id,
    label: t(`setup.steps.${id}`),
    // The disabled note is the whole explanation of the link between the two steps.
    note: isDisabled(id) ? t("setup.steps.update-note") : notes[id] ? t(notes[id]) : undefined,
    state: stateOf(id, i),
    // Not mid-save or mid-restart, where leaving the step would strand the work.
    selectable: i !== index.value && !busy.value && !isDisabled(id),
  })),
);

async function goTo(i: number) {
  if (busy.value || i === index.value || !steps.value[i] || isDisabled(steps.value[i])) return;
  const id = currentId.value;
  // Unsaved changes are saved on the way out, exactly as Next would. A failed save
  // keeps the user here with its error, instead of losing the change silently.
  if (handle.value?.dirty) {
    const result = await handle.value.next();
    if (result === "stay") return;
    if (id && result === "skip") {
      skipped.value.add(id);
      completed.value.delete(id);
    } else if (id) {
      completed.value.add(id);
      skipped.value.delete(id);
    }
  }
  // Saving can grey out the target (actions turned off, then Auto-update clicked).
  if (isDisabled(steps.value[i])) return;
  index.value = i;
}

// A restart or the cloud round trip left a marker naming the step to come back to.
// When the page came back from Cloud, the wizard owns that return: the hash is
// dropped here, synchronously during setup, and the cloud welcome is handed over
// once the wizard closes instead of opening on top of it.
const resumeAtLoad = readSetupResume();
if (resumeAtLoad && window.location.hash === "#cloudLinked") {
  markCloudWelcomePending();
  history.replaceState(history.state, "", window.location.pathname + window.location.search);
}
// A link that failed comes back to the Cloud step, which says so: the toast other links
// get would sit behind this dialog.
const linkFailed = ref(!!resumeAtLoad && !linked.value && window.location.hash === "#cloudLinkFailed");
if (linkFailed.value) {
  writeSetupResume("cloud");
  history.replaceState(history.state, "", window.location.pathname + window.location.search);
}

// Opened by hand it shows a spinner right away. Opened by itself it waits for the
// status first, so a server without the setup API never flashes an error at anyone.
async function open(startAt: SetupStepId | undefined, auto: boolean) {
  skipped.value = new Set();
  completed.value = new Set();
  reached = new Set();
  steps.value = [];
  index.value = 0;
  if (!auto) modal.value?.open();

  await fetchStatus();
  const s = status.value;
  if (!s) {
    if (auto) wizardOpen.value = false;
    return;
  }
  modal.value?.open();
  trackUsage("wizard.shown");

  // Frozen for the session, so linking Cloud or saving a toggle does not shuffle
  // the rail under the user. Auto-update is always listed and only greys out.
  steps.value = setupSteps(s, { linked: linked.value, canLink: canLink.value });
  // Reopened later: what is already set shows as done rather than as a fresh question.
  completed.value = new Set(steps.value.filter((id) => setupStepConfigured(id, s)));
  if (startAt) {
    const at = steps.value.indexOf(startAt);
    index.value = at >= 0 ? at : steps.value.length - 1;
    // Resuming after a restart or the cloud round trip: everything before was done
    // in the part of the session that just ended.
    // The welcome marker is the #cloudLinked return, which can land before the
    // cloud config has loaded.
    const cloudLinked = linked.value || cloudWelcomePending();
    for (const id of steps.value.slice(0, index.value)) {
      if (setupResumeDone(id, s, cloudLinked)) completed.value.add(id);
    }
    // A resume can name a step that has since greyed out.
    const current = steps.value[index.value];
    if (current && isDisabled(current)) index.value = Math.max(neighbor(index.value, 1), 0);
  } else if (steps.value[0] === "login" && s.authProvider !== "none") {
    index.value = 1;
  }
}

function close() {
  modal.value?.close();
  // Not left to the dialog's close event alone: the settings entry reopens by flipping
  // this, and it has to read false the moment the wizard is gone.
  wizardOpen.value = false;
}

// Escape mid-restart would clear the resume marker the restart depends on.
function onCancel(e: Event) {
  if (busy.value) e.preventDefault();
}

function onClose() {
  setupSeen.value = true;
  clearSetupResume();
  linkFailed.value = false;
  wizardOpen.value = false;
  // Linked Cloud along the way: the welcome opens from its first step. The wizard's
  // Cloud step only pitched Cloud; the welcome's first step says what leaves the
  // instance, whether streaming is on, and when the first findings arrive.
  if (cloudWelcomePending()) {
    clearCloudWelcomePending();
    requestCloudWelcome();
  }
}

function back() {
  const i = neighbor(index.value, -1);
  if (i >= 0) index.value = i;
}

const skipUsage: Partial<Record<SetupStepId, UsageKey>> = {
  login: "wizard.skip.login",
  actions: "wizard.skip.actions",
  hosts: "wizard.skip.hosts",
  cloud: "wizard.skip.cloud",
  update: "wizard.skip.update",
};

// userSkipped is false when a step's own Next leaves it unsaved (login with OIDC or
// an existing users file): the step is still marked skipped, but that was a choice
// made on it, not the Skip button, so it is not counted as one.
function advance(skip = false, userSkipped = skip) {
  const id = currentId.value;
  if (id) {
    if (skip) {
      const key = skipUsage[id];
      if (key && userSkipped) trackUsage(key);
      skipped.value.add(id);
      completed.value.delete(id);
    } else {
      completed.value.add(id);
      skipped.value.delete(id);
    }
  }
  const i = neighbor(index.value, 1);
  if (i < 0) {
    // Skipping the last step already counted as a skip, not a finish.
    if (!skip) trackUsage("wizard.finished");
    close();
    return;
  }
  index.value = i;
}

const nextButton = useTemplateRef<HTMLButtonElement>("nextButton");
const canNext = computed(() => !!handle.value && !handle.value.nextDisabled && !busy.value);
useSubmitShortcut(nextButton, () => onNext(), canNext);

async function onNext() {
  if (!handle.value) return;
  const result = await handle.value.next();
  if (result === "advance") advance();
  else if (result === "skip") advance(true, false);
  else if (result === "finish") {
    trackUsage("wizard.finished");
    close();
  }
}

const stepUsage: Record<SetupStepId, UsageKey> = {
  login: "wizard.step.login",
  actions: "wizard.step.actions",
  cloud: "wizard.step.cloud",
  hosts: "wizard.step.hosts",
  update: "wizard.step.update",
  restart: "wizard.step.restart",
};
// Once per step per opening, so going Back and forth does not count a step twice.
// Against wizard.shown this says how far people get before they leave.
let reached = new Set<SetupStepId>();

// The last step lists what is pending, so it reads a fresh status on arrival.
watch(currentId, (id) => {
  if (id && !reached.has(id)) {
    reached.add(id);
    trackUsage(stepUsage[id]);
  }
  if (id === "restart") fetchStatus();
});

let autoOpening = false;

watch(wizardOpen, (value) => {
  if (value && !modal.value?.isOpen()) {
    open(readSetupResume(), autoOpening);
    autoOpening = false;
  } else if (!value && modal.value?.isOpen()) close();
});

onMounted(() => {
  const shouldOpen = setupShouldAutoOpen({
    mode: config.mode,
    authProvider: config.authProvider,
    setupSeen: setupSeen.value,
    profile: config.profile,
    resume: resumeAtLoad,
    hideMenu: new URLSearchParams(window.location.search).has("hideMenu"),
    disabled: config.disableSetupWizard,
  });
  if (shouldOpen) {
    autoOpening = true;
    wizardOpen.value = true;
  }
});
</script>
