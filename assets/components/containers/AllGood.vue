<template>
  <button
    type="button"
    class="rounded-box border-base-content/10 bg-base-100 hover:bg-base-200/60 flex min-h-13 w-full items-center gap-3 border px-4 py-2.5 text-start transition-colors"
    data-testid="all-good"
    @click="openRail('findings')"
  >
    <mdi:check class="text-success size-5 shrink-0" />
    <span class="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2">
      <span class="font-medium">{{ $t("label.all-good") }}</span>
      <span class="text-base-content/70 text-sm">{{ $t("label.logs-clear") }}</span>
      <span class="text-base-content/50 text-xs">{{ $t("cloud-findings.last-review", { when }) }}</span>
    </span>
    <mdi:cloud-outline class="text-info size-4 shrink-0" />
  </button>
</template>

<script lang="ts" setup>
const { reviewed } = defineProps<{ reviewed: Date }>();
const { openRail } = useCloudRail();
const { locale } = useI18n();
const when = computed(() => {
  void relativeTimeTick.value;
  return toRelativeTime(reviewed, locale.value || undefined);
});
</script>
