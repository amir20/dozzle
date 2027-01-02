<template>
  <dialog ref="dialog" class="modal max-md:modal-bottom" aria-labelledby="go-to-time" @close="open = false">
    <form class="modal-box flex w-full max-w-sm flex-col gap-4" @submit.prevent="go">
      <h2 id="go-to-time" class="text-xl font-bold">{{ $t("time-range.go-to") }}</h2>
      <div class="flex gap-2">
        <input
          v-model="day"
          type="date"
          :aria-label="$t('setup.update.when-label')"
          required
          class="input min-w-0 flex-1"
          :max="dayOf(new Date())"
        />
        <input
          v-model="time"
          autofocus
          @focus="($event.target as HTMLInputElement).select()"
          class="input min-w-0 flex-1 font-mono"
          :class="{ 'input-error': time && !parseTime(time) }"
          :aria-label="$t('setup.update.time-label')"
          placeholder="14:30"
          autocomplete="off"
          spellcheck="false"
        />
      </div>
      <div class="flex justify-end gap-2">
        <button type="button" class="btn btn-sm" @click="dialog?.close()">{{ $t("button.cancel") }}</button>
        <button type="submit" class="btn btn-primary btn-sm" :disabled="!at">{{ $t("time-range.show") }}</button>
      </div>
    </form>
    <form method="dialog" class="modal-backdrop">
      <button>{{ $t("button.cancel") }}</button>
    </form>
  </dialog>
</template>

<script lang="ts" setup>
import { formatTime, parseTime } from "@/composable/logs/timeRange";

const open = useGoToTime();
const goTo = useGoToMoment();
const { visible } = useScrollContext();
const dialog = useTemplateRef<HTMLDialogElement>("dialog");

const day = ref("");
const time = ref("");
// What a date input reads and writes, in the browser's own time zone.
const dayOf = (d: Date) =>
  [d.getFullYear(), d.getMonth() + 1, d.getDate()].map((n) => String(n).padStart(2, "0")).join("-");

// A dialog taken off the page says nothing about closing.
onBeforeUnmount(() => (open.value = false));

// Opens on what is on screen, so a small change is a small edit.
watch(open, (now) => {
  if (!now) return;
  const from = visible.value?.from ?? new Date();
  day.value = dayOf(from);
  time.value = formatTime(from);
  nextTick(() => dialog.value?.showModal());
});

const at = computed(() => {
  const clock = parseTime(time.value);
  if (!day.value || !clock) return undefined;
  const [year, month, date] = day.value.split("-").map(Number);
  return new Date(year, month - 1, date, clock.h, clock.m, clock.s);
});

function go() {
  if (!at.value) return;
  dialog.value?.close();
  // Nothing was logged yet after now, so that is live.
  goTo(at.value.getTime() < Date.now() ? at.value : undefined);
}
</script>
