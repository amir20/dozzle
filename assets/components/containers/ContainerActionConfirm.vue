<template>
  <!-- In body: the single-container callers sit in a menu or a popup, and a dialog under
       a closed popover is never rendered. -->
  <Teleport to="body">
    <dialog ref="dialog" class="modal max-md:modal-bottom" :aria-labelledby="titleId" @close="plan = undefined">
      <div v-if="plan" class="modal-box flex w-full max-w-md flex-col p-0">
        <div class="flex flex-col gap-1 px-6 pt-6">
          <h2 :id="titleId" class="text-2xl font-bold">
            {{ $t(`toolbar.bulk-confirm-${plan.action}`, plan.targets.length) }}
          </h2>
          <p v-if="plan.skippedSelf" class="text-base-content/60 text-sm">{{ $t("toolbar.bulk-self-skipped") }}</p>
        </div>
        <ul
          class="border-base-content/15 bg-base-200/40 divide-base-content/10 mx-6 my-4 divide-y rounded-lg border font-mono text-sm"
        >
          <li v-for="c in plan.targets.slice(0, MAX_NAMES)" :key="c.id" class="truncate px-3 py-1.5">{{ c.name }}</li>
          <li v-if="plan.targets.length > MAX_NAMES" class="text-base-content/40 px-3 py-1.5">
            {{ $t("toolbar.bulk-more", { count: plan.targets.length - MAX_NAMES }) }}
          </li>
        </ul>
        <!-- On a phone the dialog is a bottom sheet, so its buttons clear the home indicator. -->
        <div
          class="border-base-content/10 flex flex-col gap-2 border-t px-6 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))]"
        >
          <div class="flex justify-end gap-2">
            <button type="button" class="btn btn-sm" @click="dialog?.close()">{{ $t("button.cancel") }}</button>
            <button
              type="button"
              class="btn btn-sm"
              :class="plan.action === 'start' ? 'btn-primary' : 'text-error'"
              @click="confirm"
            >
              {{ $t(`toolbar.${plan.action}`) }}
            </button>
          </div>
          <!-- Shift needs a keyboard, so a touch screen is never told about it. -->
          <p v-if="skipHint && canHover" class="text-base-content/40 text-end text-xs">
            {{ $t("toolbar.shift-click-skips") }}
          </p>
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

/**
 * Asks before a start, stop or restart, listing the containers it will touch. Opens
 * whenever `plan` is set and clears it on close, so a caller only sets it.
 */
const plan = defineModel<BulkPlan>("plan");
/** Say that shift+click skips this, on a caller that offers that. */
const { skipHint = false } = defineProps<{ skipHint?: boolean }>();
const emit = defineEmits<{ confirm: [plan: BulkPlan] }>();

const MAX_NAMES = 8;
const titleId = useId();
const dialog = useTemplateRef<HTMLDialogElement>("dialog");
watch(plan, (value) => value && nextTick(() => dialog.value?.showModal()));

function confirm() {
  const value = plan.value;
  dialog.value?.close();
  if (value) emit("confirm", value);
}
</script>
