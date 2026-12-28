<template>
  <fieldset class="fieldset">
    <legend class="fieldset-legend text-sm">{{ label }}</legend>
    <input
      v-model.number="stopIndex"
      type="range"
      min="0"
      :max="allStops.length - 1"
      step="1"
      class="range range-primary range-xs"
      :aria-label="label"
      :aria-valuetext="zeroLabel || duration"
    />
    <p class="text-base-content/60 mt-1 text-xs">
      {{ zeroLabel || hint(duration) }}
    </p>
  </fieldset>
</template>

<script lang="ts" setup>
const { stops, zeroHint } = defineProps<{
  label: string;
  /** Renders the description for the current value, e.g. "5m between alerts". */
  hint: (duration: string) => string;
  /** Shown instead of `hint` when the value is 0, for fields where 0 means "off". */
  zeroHint?: string;
  /** Values in seconds the slider snaps between. */
  stops: number[];
}>();

const model = defineModel<number>({ required: true });
const zeroLabel = computed(() => model.value === 0 && zeroHint);
const duration = computed(() => formatDuration(model.value, locale.value || undefined));

// A saved value between two stops gets a stop of its own, so the slider and the hint agree.
// Fixed at mount: if it left the list when moved off, the stops would shift under the drag.
const allStops = stops.includes(model.value) ? stops : [...stops, model.value].sort((a, b) => a - b);

const stopIndex = computed({
  get: () => allStops.indexOf(model.value),
  set: (index) => (model.value = allStops[index]),
});
</script>
