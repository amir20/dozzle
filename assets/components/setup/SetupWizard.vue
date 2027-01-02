<template>
  <dialog
    ref="dialog"
    class="modal max-md:modal-bottom outline-none"
    tabindex="-1"
    :aria-labelledby="titleId"
    @close="onClose"
    @cancel="onCancel"
  >
    <form class="modal-box flex max-h-[90vh] w-full max-w-2xl flex-col p-0" @submit.prevent="submit">
      <div class="flex items-start gap-3 px-5 pt-5 pb-4 md:px-6 md:pt-6">
        <div class="min-w-0 flex-1">
          <h2 :id="titleId" class="text-2xl font-bold">
            {{ phase === "idle" ? $t("setup.start.title") : $t("setup.title") }}
          </h2>
          <p v-if="phase === 'idle'" class="text-base-content/60 mt-1 text-sm">
            {{ $t("setup.start.found", visibleContainers.length) }}
          </p>
        </div>
        <button
          type="button"
          class="btn btn-ghost btn-sm btn-square -me-2 -mt-1 pointer-coarse:size-11"
          :aria-label="$t('setup.close')"
          :title="$t('setup.close')"
          :disabled="busy"
          @click="close"
        >
          <mdi:close class="size-5 opacity-60" />
        </button>
      </div>

      <div
        v-if="status"
        class="divide-base-content/10 border-base-content/10 min-h-0 divide-y overflow-y-auto border-t"
      >
        <div v-if="phase !== 'idle'" class="p-5 md:px-6">
          <SetupRestarting :timed-out="phase === 'timeout'" :hint="$t('setup.restart.restarting-hint')" />
        </div>

        <template v-else>
          <div v-if="!editable && accessEnvs.length" class="flex flex-col gap-3 p-5 md:px-6">
            <SetupAccessNotice :status="status" :envs="accessEnvs" />
            <!-- /data is not a volume: anything written now is gone on the next recreate. -->
            <SetupSnippet v-if="!status.dataPersisted" :code="volumeSnippet" />
          </div>

          <section class="p-5 md:px-6">
            <component :is="canAddLogin ? 'label' : 'div'" class="flex items-center gap-3">
              <mdi:lock-outline class="size-5 shrink-0 opacity-60" />
              <span class="min-w-0 flex-1">
                <span class="flex flex-wrap items-center gap-2 text-sm font-semibold">
                  {{ $t("setup.start.login") }}
                  <span v-if="status.pending.authProvider" class="status-pill status-pill-warning">
                    {{ $t("settings.after-restart") }}
                  </span>
                </span>
                <span class="text-base-content/60 mt-0.5 block text-xs">{{ $t("setup.start.login-desc") }}</span>
                <SetupLocked v-if="status.locked.authProvider" env="DOZZLE_AUTH_PROVIDER" class="mt-1" />
              </span>
              <input
                v-if="canAddLogin"
                v-model="login"
                type="checkbox"
                class="toggle toggle-primary shrink-0"
                :disabled="busy"
              />
              <span v-else class="shrink-0 text-sm" :class="{ 'text-base-content/60': !loginOn }">
                {{ loginOn ? $t("setup.restart.on") : $t("setup.restart.off") }}
              </span>
            </component>

            <div v-if="canAddLogin && login" class="mt-3 flex flex-col gap-2 md:ps-8">
              <div class="grid gap-3 sm:grid-cols-2">
                <!-- The placeholder carries the label, so aria-label keeps it announced. -->
                <input
                  ref="usernameInput"
                  v-model.trim="username"
                  type="text"
                  autocomplete="username"
                  autocapitalize="off"
                  spellcheck="false"
                  class="input h-11 w-full text-base"
                  :class="tried && !usernameValid ? 'input-error' : 'focus:input-primary'"
                  :placeholder="$t('setup.login.username')"
                  :aria-label="$t('setup.login.username')"
                  :aria-invalid="tried && !usernameValid"
                  :aria-describedby="hintId"
                  :disabled="busy"
                />
                <div class="relative">
                  <input
                    ref="passwordInput"
                    v-model="password"
                    :type="passwordShown ? 'text' : 'password'"
                    autocomplete="new-password"
                    autocapitalize="off"
                    spellcheck="false"
                    class="input h-11 w-full pe-11 text-base"
                    :class="tried && !passwordValid ? 'input-error' : 'focus:input-primary'"
                    :placeholder="$t('setup.login.password')"
                    :aria-label="$t('setup.login.password')"
                    :aria-invalid="tried && !passwordValid"
                    :aria-describedby="hintId"
                    :disabled="busy"
                  />
                  <button
                    type="button"
                    class="text-base-content/60 hover:text-base-content absolute end-0 top-0 z-1 grid size-11 cursor-pointer place-items-center"
                    :title="passwordShown ? $t('inspect.hide-value') : $t('inspect.show-value')"
                    :aria-label="`${passwordShown ? $t('inspect.hide-value') : $t('inspect.show-value')}: ${$t('setup.login.password')}`"
                    :disabled="busy"
                    data-testid="show-password"
                    @click="passwordShown = !passwordShown"
                  >
                    <mdi:eye-off-outline v-if="passwordShown" class="size-5" />
                    <mdi:eye-outline v-else class="size-5" />
                  </button>
                </div>
              </div>
              <p
                :id="hintId"
                class="text-xs"
                :class="tried && !(usernameValid && passwordValid) ? 'text-error' : 'text-base-content/60'"
              >
                {{ $t("setup.login.password-hint") }}
              </p>
              <a
                href="https://dozzle.dev/guide/authentication"
                target="_blank"
                rel="noreferrer noopener"
                class="link link-hover text-primary w-fit text-sm pointer-coarse:py-3"
              >
                {{ $t("setup.start.login-other") }}
                <mdi:open-in-new class="inline size-3.5 align-[-0.1em] opacity-60" />
              </a>
            </div>
            <!-- The account is already there, so only the provider is missing, which is set in compose. -->
            <div v-else-if="editable && usersFileOnly" class="mt-3 flex flex-col gap-3 md:ps-8">
              <p class="text-base-content/60 text-xs">{{ $t("setup.login.users-exist") }}</p>
              <SetupSnippet :code="SIMPLE_LOGIN_SNIPPET" />
            </div>
          </section>

          <section class="p-5 md:px-6">
            <component :is="canSetActions ? 'label' : 'div'" class="flex items-center gap-3">
              <mdi:power class="size-5 shrink-0 opacity-60" />
              <span class="min-w-0 flex-1">
                <span class="flex flex-wrap items-center gap-2 text-sm font-semibold">
                  {{ $t("setup.start.actions") }}
                  <span v-if="status.pending.enableActions != null" class="status-pill status-pill-warning">
                    {{ $t("settings.after-restart") }}
                  </span>
                </span>
                <span class="text-base-content/60 mt-0.5 block text-xs">{{ $t("setup.actions.actions-desc") }}</span>
                <SetupLocked v-if="status.locked.enableActions" env="DOZZLE_ENABLE_ACTIONS" class="mt-1" />
              </span>
              <input
                v-if="canSetActions"
                v-model="actions"
                type="checkbox"
                class="toggle toggle-primary shrink-0"
                :disabled="busy"
              />
              <span v-else class="shrink-0 text-sm" :class="{ 'text-base-content/60': !savedActions }">
                {{ savedActions ? $t("setup.restart.on") : $t("setup.restart.off") }}
              </span>
            </component>
          </section>

          <section v-if="cloudMounted" class="flex items-center gap-3 p-5 md:px-6">
            <mdi:cloud class="text-info size-5 shrink-0" />
            <div class="min-w-0 flex-1">
              <div class="text-sm font-semibold">{{ $t("cloud.title") }}</div>
              <p class="text-base-content/60 mt-0.5 text-xs">{{ $t("setup.start.cloud-desc") }}</p>
            </div>
            <span v-if="linked" class="text-success flex shrink-0 items-center gap-1 text-sm">
              <mdi:check class="size-4" />
              {{ $t("setup.hosts.connected") }}
            </span>
            <button
              v-else
              type="button"
              class="btn btn-sm shrink-0 pointer-coarse:h-11"
              :disabled="busy"
              @click="connect"
            >
              <span v-if="connecting" class="loading loading-spinner loading-xs"></span>
              {{ $t("cloud.welcome.chat-connect") }}
            </button>
          </section>

          <div v-if="manual" class="flex flex-col gap-3 p-5 md:px-6">
            <p class="text-sm">{{ $t("setup.restart.manual") }}</p>
            <SetupSnippet :code="setupEnvSnippet(status)" />
          </div>
        </template>
      </div>
      <div v-else-if="loading" class="flex justify-center py-10">
        <span class="loading loading-spinner loading-sm"></span>
      </div>
      <InlineNotice v-else type="error" class="mx-5 mb-5 md:mx-6">{{ $t("setup.error.load") }}</InlineNotice>

      <!-- Outside the scrolling part, so a refused save is never below the fold. On a phone
           the dialog is a bottom sheet, so its button clears the home indicator. -->
      <div
        v-if="status && phase === 'idle'"
        class="border-base-content/10 flex flex-col gap-3 border-t px-5 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))] md:px-6"
      >
        <InlineNotice v-if="error || restartError" type="error" role="alert">{{ error || restartError }}</InlineNotice>
        <div class="flex items-center gap-3 max-sm:flex-col max-sm:items-stretch">
          <p class="text-base-content/60 min-w-0 flex-1 text-xs">{{ $t("setup.start.more") }}</p>
          <button type="submit" class="btn btn-primary sm:btn-sm shrink-0 pointer-coarse:h-11" :disabled="busy">
            <span v-if="saving" class="loading loading-spinner loading-xs"></span>
            {{ manual && !changed ? $t("setup.restart.done") : $t("setup.start.save") }}
          </button>
        </div>
      </div>
    </form>
  </dialog>
</template>

<script lang="ts" setup>
// The first-run setup: what most people change right after installing, on one screen.
// Everything in it, and everything else, is in Settings too.
const { t } = useI18n();
const route = useRoute();
const router = useRouter();
const { status, loading, loadError, wizardOpen, fetchStatus, createAccount, saveConfig } = useSetup();
const { phase, error: restartError, restartNow } = useSetupRestart();
const { linked, mounted: cloudMounted } = useCloudSurface();
const { requestCloudWelcome } = useCloudWelcome();
const setupSeen = useProfileStorage("setupSeen", false);
const { visibleContainers } = storeToRefs(useContainerStore());

const titleId = useId();
const hintId = useId();
const dialog = useTemplateRef<HTMLDialogElement>("dialog");
const usernameInput = useTemplateRef<HTMLInputElement>("usernameInput");
const passwordInput = useTemplateRef<HTMLInputElement>("passwordInput");

const volumeSnippet = `services:
  dozzle:
    image: amir20/dozzle:latest
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - dozzle_data:/data
volumes:
  dozzle_data:`;

const login = ref(false);
const username = ref("");
const password = ref("");
const passwordShown = ref(false);
const actions = ref(false);
// A save was refused for what is typed, so the fields say so.
const tried = ref(false);
const saving = ref(false);
const connecting = ref(false);
const error = ref("");
const busy = computed(() => saving.value || connecting.value || phase.value === "restarting");

const usernameValid = computed(() => setupUsernameValid(username.value));
const passwordValid = computed(() => setupPasswordValid(password.value));

const editable = computed(() => !!status.value && setupCanEdit(status.value));
const loginOn = computed(() => status.value?.authProvider !== "none" || !!status.value?.pending.authProvider);
// A users.yml without a provider: the server never overwrites one.
const usersFileOnly = computed(
  () => !loginOn.value && !status.value?.locked.authProvider && !!status.value?.usersFileExists,
);
const canAddLogin = computed(
  () => editable.value && !loginOn.value && !status.value?.locked.authProvider && !usersFileOnly.value,
);
const savedActions = computed(() => !!status.value && setupToggles(status.value).enableActions);
const canSetActions = computed(() => editable.value && !status.value?.locked.enableActions);

const addsLogin = computed(() => canAddLogin.value && login.value);
const changesActions = computed(() => canSetActions.value && actions.value !== savedActions.value);
const changed = computed(() => addsLogin.value || changesActions.value);
// Saved, but this Dozzle can't restart itself for this browser.
const manual = computed(() => !!status.value && setupHasPending(status.value) && !setupCanRestartNow(status.value));

// The env vars that would still change something here.
const accessEnvs = computed(() => [
  ...(status.value?.locked.authProvider || loginOn.value ? [] : ["DOZZLE_AUTH_PROVIDER"]),
  ...(status.value?.locked.enableActions ? [] : ["DOZZLE_ENABLE_ACTIONS"]),
]);

// False when something on screen needs fixing first. Login goes first: if the rest fails,
// what is saved is the part that protects the install.
async function save(): Promise<boolean> {
  error.value = "";
  if (addsLogin.value && !(usernameValid.value && passwordValid.value)) {
    tried.value = true;
    (usernameValid.value ? passwordInput : usernameInput).value?.focus();
    return false;
  }
  saving.value = true;
  try {
    if (addsLogin.value) await createAccount({ username: username.value, password: password.value });
    if (changesActions.value) await saveConfig({ enableActions: actions.value });
    // Without a fresh status nothing would say a restart is due, and login would stay off unnoticed.
    if (loadError.value) throw new Error("setup status not loaded");
    return true;
  } catch (e) {
    error.value = t(setupSaveErrorKey(e));
    // The window may have closed, or the account was saved but its answer was lost: a stale
    // form would be refused on every retry and never reach the restart.
    await fetchStatus();
    return false;
  } finally {
    saving.value = false;
  }
}

async function submit() {
  if (busy.value || !status.value) return;
  const hadChanges = changed.value;
  if (!(await save())) return;
  // The compose lines just appeared; the next click leaves.
  if (hadChanges && manual.value) return;
  const to = route.path.startsWith("/settings") ? "/" : route.fullPath;

  if (setupHasPending(status.value) && !manual.value) {
    setupSeen.value = true;
    // The page that comes back checks the restart did apply what was saved.
    writeSetupResume("restart");
    if (await restartNow({ to, beforeReturn: signIn })) trackUsage("wizard.finished");
    else clearSetupResume();
    return;
  }
  trackUsage("wizard.finished");
  close();
  router.push(to);
}

// The account was made on this page, so nobody has to type it again. If it fails, the
// page that comes back is the sign-in page.
async function signIn() {
  if (!username.value || !password.value) return;
  const body = new FormData();
  body.set("username", username.value);
  body.set("password", password.value);
  await fetch(withBase("/api/token"), { method: "POST", body });
}

// Linking leaves the page, so what is on screen is saved first. It waits for the restart
// that the button here starts once the user is back.
async function connect() {
  if (!(await save())) return;
  connecting.value = true;
  writeSetupResume("cloud");
  try {
    await startCloudLink("setup");
  } catch {
    // Nothing left the page, so there is nothing to resume.
    clearSetupResume();
    error.value = t("setup.error.generic");
    connecting.value = false;
  }
}
// Back from the browser's page cache, spinner and all.
useEventListener(window, "pageshow", () => (connecting.value = false));

// A restart or the cloud round trip left a marker. When the page came back from Cloud,
// this dialog owns that return: the hash is dropped here, synchronously during setup, and
// the cloud welcome is handed over once it closes instead of opening on top of it.
const resumeAtLoad = readSetupResume();
if (resumeAtLoad && window.location.hash === "#cloudLinked") {
  markCloudWelcomePending();
  history.replaceState(history.state, "", window.location.pathname + window.location.search);
}
// A link that failed is said here: the toast other links get would sit behind this dialog.
const linkFailed = !!resumeAtLoad && !linked.value && window.location.hash === "#cloudLinkFailed";
if (linkFailed) history.replaceState(history.state, "", window.location.pathname + window.location.search);

// Opened by hand it shows a spinner right away. Opened by itself it waits for the
// status first, so a server without the setup API never flashes an error at anyone.
async function open(auto: boolean) {
  login.value = tried.value = passwordShown.value = false;
  username.value = password.value = error.value = restartError.value = "";
  phase.value = "idle";
  if (!auto) show();

  await fetchStatus();
  const s = status.value;
  if (!s) {
    if (auto) wizardOpen.value = false;
    return;
  }
  actions.value = savedActions.value;
  if (auto && resumeAtLoad === "restart") {
    // Applied: the page that came back is the end of setup.
    if (!setupHasPending(s)) return finish();
    error.value = t("setup.error.generic");
  } else if (auto && linkFailed) error.value = t("setup.error.generic");
  show();
  trackUsage("wizard.shown");
}

function show() {
  if (dialog.value?.open) return;
  dialog.value?.showModal();
  // showModal() lands focus (and a ring) on the close button.
  dialog.value?.focus();
}

function close() {
  dialog.value?.close();
  // Not left to the dialog's close event alone: Settings reopens it by flipping this,
  // and it has to read false the moment the dialog is gone.
  wizardOpen.value = false;
}

// Escape mid-restart would clear the marker the restart depends on.
function onCancel(e: Event) {
  if (busy.value) e.preventDefault();
}

function onClose() {
  setupSeen.value = true;
  password.value = "";
  finish();
}

function finish() {
  clearSetupResume();
  wizardOpen.value = false;
  // Linked Cloud along the way: the welcome says what leaves the instance, whether
  // streaming is on, and when the first findings arrive.
  if (cloudWelcomePending()) {
    clearCloudWelcomePending();
    requestCloudWelcome();
  }
}

let autoOpening = false;

watch(wizardOpen, (value) => {
  if (value && !dialog.value?.open) {
    open(autoOpening);
    autoOpening = false;
  } else if (!value && dialog.value?.open) close();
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
  } else if (wizardOpen.value) open(false); // Asked for before this was loaded.
});
</script>
