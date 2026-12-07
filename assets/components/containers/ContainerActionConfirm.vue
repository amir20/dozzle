<template>
  <!-- In body: the single-container callers sit in a menu or a popup, and a dialog under
       a closed popover is never rendered. -->
  <Teleport to="body">
    <dialog ref="dialog" class="modal max-md:modal-bottom" :aria-labelledby="titleId" @close="plan = undefined">
      <div v-if="plan" class="modal-box flex w-full max-w-md flex-col p-0">
        <div class="flex items-center gap-4 px-6 pt-6">
          <!-- Severity rides on the glyph; the panel stays neutral. -->
          <div class="grid size-11 shrink-0 place-items-center rounded-full" :class="look.tint">
            <component :is="look.icon" class="size-5" />
          </div>
          <div class="flex min-w-0 flex-col gap-1">
            <h2 :id="titleId" class="text-xl font-bold">
              {{ $t(`toolbar.bulk-confirm-${plan.action}`, plan.targets.length) }}
            </h2>
            <p v-if="plan.skippedSelf" class="text-base-content/60 text-sm">{{ $t("toolbar.bulk-self-skipped") }}</p>
          </div>
        </div>
        <ul
          class="border-base-content/15 bg-base-200/40 divide-base-content/10 mx-6 my-5 max-h-72 divide-y overflow-y-auto rounded-lg border font-mono text-sm"
        >
          <li v-for="c in plan.targets.slice(0, MAX_NAMES)" :key="c.id" class="flex items-center gap-2.5 px-3 py-2">
            <octicon:container-24 class="size-4 shrink-0 opacity-60" />
            <span class="truncate">{{ c.name }}</span>
          </li>
          <li v-if="plan.targets.length > MAX_NAMES" class="text-base-content/40 px-3 py-2">
            {{ $t("toolbar.bulk-more", { count: plan.targets.length - MAX_NAMES }) }}
          </li>
        </ul>
        <!-- On a phone the dialog is a bottom sheet, so its buttons clear the home indicator. -->
        <div
          class="border-base-content/10 flex items-center gap-2 border-t px-6 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))]"
        >
          <!-- Shift needs a keyboard, so a touch screen is never told about it. -->
          <p v-if="skipHint && canHover" class="text-base-content/40 flex items-center gap-1.5 text-xs">
            <mdi:keyboard-outline class="size-3.5" />
            {{ $t("toolbar.shift-click-skips") }}
          </p>
          <div class="ms-auto flex gap-2">
            <button type="button" class="btn btn-sm" @click="dialog?.close()">{{ $t("button.cancel") }}</button>
            <button
              type="button"
              class="btn btn-sm"
              :class="plan.action === 'start' ? 'btn-primary' : 'text-error'"
              @click="confirm"
            >
              <component :is="look.icon" class="size-4" />
              {{ $t(`toolbar.${plan.action}`) }}
            </button>
          </div>
        </div>
      </div>
      <form method="dialog" class="modal-backdrop">
        <button>{{ $t("button.cancel") }}</button>
      </form>
    </dialog>
  </Teleport>
</template>

<script lang="ts" setup>
import type { BulkPlan } from "@/composable/containers/bulkContainerActions";
import IconStop from "~icons/carbon/stop-filled-alt";
import IconRestart from "~icons/carbon/restart";
import IconPlay from "~icons/carbon/play";

/**
 * Asks before a start, stop or restart, listing the containers it will touch. Opens
 * whenever `plan` is set and clears it on close, so a caller only sets it.
 */
const plan = defineModel<BulkPlan>("plan");
/** Say that shift+click skips this, on a caller that offers that. */
const { skipHint = false } = defineProps<{ skipHint?: boolean }>();
const emit = defineEmits<{ confirm: [plan: BulkPlan] }>();

const MAX_NAMES = 8;
// The same glyphs the menus use, so the dialog reads as the button that opened it.
const LOOKS = {
  stop: { icon: IconStop, tint: "bg-error/10 text-error" },
  restart: { icon: IconRestart, tint: "bg-warning/10 text-warning" },
  start: { icon: IconPlay, tint: "bg-success/10 text-success" },
};
const look = computed(() => LOOKS[plan.value?.action ?? "stop"]);
const titleId = useId();
const dialog = useTemplateRef<HTMLDialogElement>("dialog");
watch(plan, (value) => value && nextTick(() => dialog.value?.showModal()));

function confirm() {
  const value = plan.value;
  dialog.value?.close();
  if (value) emit("confirm", value);
}
</script>
