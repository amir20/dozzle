<template>
  <!-- A crash is a question Cloud can answer now, so it offers that. Any other stop
       only says what would have outlived the run. -->
  <div
    v-if="crashed && !hidden"
    class="text-base-content/60 flex min-w-0 items-center gap-1 text-xs"
    data-testid="ask-crash"
  >
    <button type="button" class="link link-hover flex min-w-0 items-center gap-1" @click="askWhy">
      <mdi:message-question-outline class="size-3.5 shrink-0" />
      <span class="truncate">{{ $t("cloud.ask.crash-link") }}</span>
    </button>
    <button
      type="button"
      class="icon-btn shrink-0"
      :title="$t('hint.dismiss')"
      :aria-label="$t('hint.dismiss')"
      @click="hidden = true"
    >
      <mdi:close class="size-3.5" />
    </button>
  </div>
  <RouterLink
    v-else-if="crashed === false"
    to="/settings/cloud"
    class="link link-hover text-base-content/60 flex min-w-0 items-center gap-1 text-xs"
    :title="$t('removed-container.stats-connect')"
    data-testid="stats-connect"
  >
    <mdi:cloud-outline class="size-3.5 shrink-0" />
    <span class="truncate">{{ $t("removed-container.stats-connect") }}</span>
  </RouterLink>
</template>

<script lang="ts" setup>
import type { ContainerInspect } from "@/types/Container";
import type { Container } from "@/models/Container";

const { container } = defineProps<{ container: Container }>();
const { t } = useI18n();

// Exits that mean someone stopped it, the same list as the starter alert's rule.
const STOPPED_ON_PURPOSE = [0, 130, 143, 137];

// Undefined until the inspect answers, so the line never swaps under the pointer.
const crashed = ref<boolean>();
const hidden = useStorage("DOZZLE_CRASH_HINT_HIDDEN", false);

onMounted(async () => {
  // Never started: there is no exit to ask about.
  if (container.state === "created") return void (crashed.value = false);
  try {
    const res = await fetch(withBase(`/api/hosts/${container.host}/containers/${container.id}/inspect`));
    if (!res.ok) throw new Error(res.statusText);
    const { exitCode, oomKilled }: ContainerInspect = await res.json();
    crashed.value = oomKilled || !STOPPED_ON_PURPOSE.includes(exitCode);
  } catch {
    crashed.value = false;
  }
});

const askWhy = () => linkToAsk("crash", { container, question: t("cloud.ask.crash-question") });
</script>
