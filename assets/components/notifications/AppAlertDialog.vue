<template>
  <!-- In body: the toolbar sits in a popover, and a dialog under a closed one is never rendered. -->
  <Teleport to="body">
    <dialog ref="dialog" class="modal max-md:modal-bottom" :aria-labelledby="titleId">
      <!-- Focused on opening: while it loads only the backdrop's button is enabled, and a key there would close it. -->
      <form
        tabindex="-1"
        autofocus
        class="modal-box divide-base-content/10 flex w-full max-w-md flex-col divide-y p-0 outline-none"
        data-testid="app-alert-panel"
        @submit.prevent="save"
      >
        <div class="px-5 pt-5 pb-3">
          <h2 :id="titleId" class="text-xl font-bold wrap-anywhere">{{ $t("app-alert.title", { name }) }}</h2>
          <p class="text-base-content/60 mt-1 text-sm">{{ $t("app-alert.subtitle") }}</p>
        </div>
        <SettingRow
          v-for="alert in offered"
          :key="alert.id"
          tag="label"
          class="cursor-pointer px-5"
          :label="$t(`app-alert.${alert.id}`)"
          :description="$t(`app-alert.${alert.id}-hint`)"
        >
          <input
            v-model="wanted"
            type="checkbox"
            class="toggle toggle-primary"
            :value="alert.id"
            :disabled="!loaded || isSaving"
            :data-testid="`app-alert-${alert.id}`"
          />
        </SettingRow>
        <!-- On a phone the dialog is a bottom sheet, so its buttons clear the home indicator. -->
        <div class="flex flex-col gap-2 px-5 pt-4 pb-[max(0.75rem,env(safe-area-inset-bottom))]">
          <InlineNotice v-if="error" type="error">{{ error }}</InlineNotice>
          <div class="flex items-center gap-2 text-sm">
            <span class="text-base-content/60 shrink-0">{{ $t("app-alert.send-to") }}</span>
            <Popover
              v-if="destination"
              class="min-w-0"
              panel-class="rounded-box border-base-content/20 bg-base-200 max-h-72 w-64 overflow-auto border p-2 shadow-sm"
            >
              <template #trigger>
                <button
                  type="button"
                  class="btn btn-ghost btn-sm max-w-full flex-nowrap pointer-coarse:h-11"
                  data-testid="app-alert-destination"
                >
                  <mdi:webhook v-if="destination.type === 'webhook'" class="size-4 shrink-0 opacity-60" />
                  <mdi:cloud v-else class="text-info size-4 shrink-0" />
                  <span class="truncate">{{ destination.name }}</span>
                  <mdi:chevron-down class="shrink-0 opacity-60" />
                </button>
              </template>
              <ul class="menu w-full flex-nowrap p-0">
                <li v-for="dest in destinations" :key="dest.id">
                  <button
                    type="button"
                    class="pointer-coarse:min-h-11"
                    :class="{ 'menu-active': dest.id === dispatcherId }"
                    @click="dispatcherId = dest.id"
                  >
                    <mdi:webhook v-if="dest.type === 'webhook'" />
                    <mdi:cloud v-else class="text-info" />
                    <span class="truncate">{{ dest.name }}</span>
                  </button>
                </li>
              </ul>
            </Popover>
            <button
              v-else-if="loaded"
              type="button"
              class="btn btn-ghost btn-sm min-w-0 gap-1 px-2 pointer-coarse:h-11"
              data-testid="app-alert-add-destination"
              @click="addDestination"
            >
              <mdi:plus class="shrink-0" />
              {{ $t("notifications.add-destination") }}
            </button>
            <button type="submit" class="btn btn-primary btn-sm ms-auto pointer-coarse:h-11" :disabled="!canSave">
              <span v-if="isSaving" class="loading loading-spinner loading-xs"></span>
              {{ $t("notifications.alert-form.save") }}
            </button>
          </div>
          <button
            type="button"
            class="link link-primary self-start py-1 text-sm no-underline pointer-coarse:min-h-11"
            :disabled="!loaded"
            data-testid="app-alert-more"
            @click="moreOptions"
          >
            {{ $t("label.more-options") }}
          </button>
        </div>
      </form>
      <form method="dialog" class="modal-backdrop">
        <button>{{ $t("button.cancel") }}</button>
      </form>
    </dialog>
  </Teleport>
</template>

<script lang="ts" setup>
import type { Container } from "@/models/Container";
import type { Dispatcher, NotificationRule } from "@/types/notifications";
import { alertTargetFor, APP_ALERTS } from "@/composable/notifications/alertForm";
// Both only ever open in the drawer, so they load when it does.
const AlertForm = defineAsyncComponent(() => import("./AlertForm.vue"));
const DestinationForm = defineAsyncComponent(() => import("./DestinationForm.vue"));

type AppAlert = (typeof APP_ALERTS)[number];

const { t } = useI18n();
const showDrawer = useDrawer();
const titleId = useId();
const dialog = useTemplateRef<HTMLDialogElement>("dialog");

// Kept from the click: the view can move to another container while this is open.
const target = shallowRef<Container>();
const name = computed(() => target.value && alertTargetFor(target.value).name);
const containerExpression = computed(() => (target.value ? alertTargetFor(target.value).expression : ""));
// Exits and out of memory are reported on Kubernetes too, health checks are not.
const offered = computed(() =>
  APP_ALERTS.filter((a) => a.id !== "unhealthy" || !target.value?.labels["@k8s.workload.kind"]),
);

const rules = shallowRef<NotificationRule[]>([]);
const destinations = shallowRef<Dispatcher[]>([]);
const wanted = ref<AppAlert["id"][]>([]);
const dispatcherId = ref(-1);
// Where the saved rules send. They only move when another one is picked.
let savedDispatcherId = -1;
const destination = computed(() => destinations.value.find((d) => d.id === dispatcherId.value));
const loaded = ref(false);
const isSaving = ref(false);
const error = ref("");

// A rule edited to match something else is no longer this panel's to show, change or delete.
const rulesFor = (alert: AppAlert) =>
  rules.value.filter(
    (r) =>
      r.containerExpression === containerExpression.value &&
      (r.eventExpression ?? "") === alert.eventExpression &&
      r.logExpression === alert.logExpression &&
      !r.metricExpression,
  );
const saved = computed(() => offered.value.flatMap(rulesFor));
const canSave = computed(
  () =>
    loaded.value &&
    !isSaving.value &&
    (wanted.value.length ? !!destination.value : saved.value.some((rule) => rule.enabled)),
);

async function request<T>(path: string, method = "GET", body?: object): Promise<T> {
  const res = await fetch(withBase(`/api/notifications/${path}`), {
    method,
    headers: { "Content-Type": "application/json" },
    body: body && JSON.stringify(body),
  });
  if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error ?? t("error.something-went-wrong"));
  return (method === "DELETE" ? undefined : await res.json()) as T;
}
const messageOf = (e: unknown) => (e instanceof Error ? e.message : t("error.something-went-wrong"));

async function open(container: Container) {
  target.value = container;
  loaded.value = false;
  error.value = "";
  wanted.value = [];
  dispatcherId.value = -1;
  dialog.value?.showModal();
  try {
    const answers = await Promise.all([request<NotificationRule[]>("rules"), request<Dispatcher[]>("dispatchers")]);
    // Opened for another container meanwhile.
    if (target.value !== container) return;
    [rules.value, destinations.value] = answers;
    // A paused rule tells nobody, so it shows as off.
    wanted.value = saved.value.length
      ? offered.value.filter((a) => rulesFor(a).some((r) => r.enabled)).map((a) => a.id)
      : offered.value.filter((a) => a.eventExpression).map((a) => a.id);
    savedDispatcherId = (saved.value.find((r) => r.enabled) ?? saved.value[0])?.dispatcher?.id ?? -1;
    dispatcherId.value = savedDispatcherId >= 0 ? savedDispatcherId : (destinations.value[0]?.id ?? -1);
    loaded.value = true;
  } catch (e) {
    if (target.value === container) error.value = messageOf(e);
  }
}

const newRule = (alert: AppAlert) => ({
  name: t(`app-alert.${alert.id}-rule`, { name: name.value }),
  containerExpression: containerExpression.value,
  eventExpression: alert.eventExpression,
  logExpression: alert.logExpression,
  cooldown: alert.cooldown,
  dispatcherId: dispatcherId.value,
});

async function save() {
  if (!canSave.value) return;
  isSaving.value = true;
  error.value = "";
  try {
    for (const alert of offered.value) {
      const existing = rulesFor(alert);
      if (!wanted.value.includes(alert.id)) {
        for (const rule of existing.filter((r) => r.enabled)) await request(`rules/${rule.id}`, "DELETE");
      } else if (!existing.length) {
        await request("rules", "POST", { ...newRule(alert), enabled: true });
      } else {
        // A paused one beside one that is on stays paused.
        const on = existing.filter((r) => r.enabled);
        for (const rule of on.length ? on : existing) {
          if (rule.enabled && rule.dispatcher && dispatcherId.value === savedDispatcherId) continue;
          await request(`rules/${rule.id}`, "PATCH", { enabled: true, dispatcherId: dispatcherId.value });
        }
      }
    }
    dialog.value?.close();
  } catch (e) {
    error.value = messageOf(e);
    // Some may have been saved, and trying again must not make them twice.
    loaded.value = false;
    const now = await request<NotificationRule[]>("rules").catch(() => undefined);
    if (now) {
      rules.value = now;
      loaded.value = true;
    }
  } finally {
    isSaving.value = false;
  }
}

// The full form holds one rule: the first one ticked.
function moreOptions() {
  const chosen = offered.value.find((a) => wanted.value.includes(a.id)) ?? offered.value[0];
  const [alert] = rulesFor(chosen);
  const alertType = chosen.eventExpression ? "event" : "log";
  dialog.value?.close();
  showDrawer(AlertForm, alert ? { alert } : { prefill: { ...newRule(chosen), alertType } }, "lg");
}

function addDestination() {
  dialog.value?.close();
  const onCreated = (created?: Dispatcher) => {
    if (!created) return;
    destinations.value = [created];
    dispatcherId.value = created.id;
    dialog.value?.showModal();
  };
  showDrawer(DestinationForm, { onCreated }, "md");
}

defineExpose({ open });
</script>
