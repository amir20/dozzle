<template>
  <dialog ref="panel" class="modal-right modal items-start outline-hidden backdrop:bg-none">
    <!-- On a phone the drawer is a screen of its own: a sliver of page beside it is too
         narrow to read and too narrow to tap as a backdrop. -->
    <div class="modal-box" :width="maximized || isMobile ? 'full' : width">
      <!-- h-full gives an occupant's min-h-full something to resolve against, so a short
           form's mt-auto footer reaches the bottom instead of stopping under its content. -->
      <div class="pt-safe relative h-full">
        <div class="absolute end-0 z-10 flex items-center gap-3">
          <button
            v-if="!isMobile"
            class="icon-btn hover:text-base-content/60 outline-hidden"
            type="button"
            :title="maximized ? $t('drawer.restore') : $t('drawer.maximize')"
            :aria-label="maximized ? $t('drawer.restore') : $t('drawer.maximize')"
            @click="maximized = !maximized"
          >
            <mdi:arrow-collapse v-if="maximized" />
            <mdi:arrow-expand v-else />
          </button>
          <button
            v-if="isMobile || !canHover"
            class="icon-btn pointer-coarse:size-11"
            type="button"
            :title="$t('button.close')"
            :aria-label="$t('button.close')"
            @click="requestClose"
          >
            <mdi:close />
          </button>
          <button
            v-else
            class="icon-btn swap hover:swap-active outline-hidden"
            type="button"
            :title="$t('button.close')"
            :aria-label="$t('button.close')"
            @click="requestClose"
          >
            <mdi:keyboard-esc class="swap-off" />
            <mdi:close class="swap-on" />
          </button>
        </div>
        <slot v-if="open" :close="requestClose"></slot>
      </div>
    </div>
    <!-- Out of the tab order: a pointer target, and Esc already does what it does. -->
    <button class="modal-backdrop cursor-pointer" type="button" tabindex="-1" @click="requestClose">close</button>
  </dialog>
</template>
<script setup lang="ts">
import { type DrawerWidth, type DrawerCloseGuard } from "@/composable/app/drawer";
const panel = useTemplateRef<HTMLDialogElement>("panel");

const open = ref(false);
const maximized = ref(false);
const { width, closeGuard } = defineProps<{
  width: DrawerWidth;
  /** Set by the drawer's occupant to veto a close, e.g. to confirm discarding a form. */
  closeGuard?: DrawerCloseGuard | null;
}>();

function close() {
  panel.value?.close();
}

/** Every close path goes through the guard: Esc, the backdrop, the close button, the slot. */
function requestClose() {
  if (closeGuard && !closeGuard()) return;
  close();
}

defineExpose({
  open: () => {
    open.value = true;
    maximized.value = false;
    panel.value?.showModal();
  },
  close,
});

// Esc closes a native dialog without going through any of our handlers.
useEventListener(panel, "cancel", (event: Event) => {
  if (closeGuard && !closeGuard()) event.preventDefault();
});
useEventListener(panel, "close", () => (open.value = false));
</script>
<style scoped>
@reference "@/main.css";

.modal-right :where(.modal-box) {
  /* dvh, not lvh or 100vh: on iOS those are the largest viewport, which runs under the
     browser's toolbar, so a footer pinned to the bottom of the drawer lands off screen. */
  @apply bg-base-100 fixed end-0 h-dvh max-h-dvh translate-x-24 scale-100 rounded-none shadow-none rtl:-translate-x-24;
  /* A dialog sits in the top layer, out of reach of the body's safe-area padding. The
     iPhone Duo reports its side status column as a right inset, and the close button
     landed under it. */
  padding-left: calc(1.5rem + env(safe-area-inset-left));
  padding-right: calc(1.5rem + env(safe-area-inset-right));

  &[width="md"] {
    @apply max-w-3xl;
  }

  &[width="lg"] {
    @apply max-w-5xl;
  }

  &[width="full"] {
    @apply w-full max-w-full;
  }
}

.modal-right[open] .modal-box {
  @apply translate-x-0;
}
</style>
