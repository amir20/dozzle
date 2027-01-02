<template>
  <!-- What the next restart changes, on one line. -->
  <p class="text-base-content/60 text-xs">
    <template v-for="(row, i) in rows" :key="row.key">
      <span v-if="i > 0"> · </span>
      {{ row.label }} <span class="font-mono font-semibold">{{ row.value }}</span>
    </template>
  </p>
</template>

<script lang="ts" setup>
import type { SetupStatus } from "@/composable/setup/setup";

const { status } = defineProps<{ status: SetupStatus }>();

const { t } = useI18n();

const labels = {
  auth: "setup.restart.change-auth",
  actions: "setup.actions.actions-label",
  shell: "setup.actions.shell-label",
  update: "setup.steps.update",
} as const;

const rows = computed(() =>
  setupPendingChanges(status).map((change) => {
    let value: string;
    if (typeof change.value === "boolean") value = change.value ? t("setup.restart.on") : t("setup.restart.off");
    else if (change.key === "update")
      value = `${change.value === "daily" ? t("setup.update.daily") : t("setup.update.weekly")} · ${change.time}`;
    else value = change.value;
    return { key: change.key, label: t(labels[change.key]), value };
  }),
);
</script>
