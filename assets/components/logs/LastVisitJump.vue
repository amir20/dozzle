<template>
  <!-- Takes the free space of the header, so the stats after it stay where they are. On a phone the name needs their room. -->
  <button
    v-if="above"
    type="button"
    class="btn btn-ghost btn-sm text-primary ms-auto h-7 min-h-7 shrink-0 gap-1 px-2 text-xs font-normal whitespace-nowrap pointer-coarse:h-11 max-sm:[&+*]:hidden [&~*]:ms-0!"
    :title="label"
    :aria-label="label"
    data-testid="last-visit"
    @click="jump"
  >
    <mdi:arrow-up class="size-3.5" />
    <span class="@max-xl:hidden">{{ label }}</span>
    <span class="@xl:hidden">{{ time }}</span>
  </button>
</template>

<script lang="ts" setup>
import { appPageKey } from "@/composable/logs/appPage";

const visit = inject(appPageKey, undefined)?.visit;
const { visible } = useScrollContext();
const { t } = useI18n();
const goTo = useGoToMoment();

// Only while the place is above what is on screen.
const above = computed(() => {
  const last = visit?.last.value;
  if (!last || !visit?.hasNew.value || !visible.value) return false;
  return visible.value.from.getTime() > (visit.place.value ?? last.line);
});

const time = useVisitTime(() => new Date(visit?.last.value?.since ?? 0), true);
const label = computed(() => {
  const count = visit?.count.value;
  return count
    ? t("last-visit.count", { count, time: time.value }, count)
    : t("last-visit.since", { time: time.value });
});

function jump() {
  const marker = document.querySelector("[data-last-visit]");
  if (marker) marker.scrollIntoView({ block: "center" });
  else goTo(new Date(visit!.last.value!.line));
}
</script>
