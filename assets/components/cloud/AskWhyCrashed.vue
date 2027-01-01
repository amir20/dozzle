<template>
  <button
    v-if="crashed"
    type="button"
    class="link link-hover text-base-content/60 flex items-center gap-1 font-sans text-sm"
    data-testid="ask-crash"
    @click="askWhy"
  >
    <mdi:cloud-outline class="text-info size-4 shrink-0" />
    {{ $t("cloud.ask.crash-link") }}
  </button>
</template>

<script lang="ts" setup>
import type { ContainerInspect } from "@/types/Container";
import type { Container } from "@/models/Container";

const { container } = defineProps<{ container: Container }>();
const { t } = useI18n();
const { showToast } = useToast();

// Exits that mean someone stopped it, the same list as the starter alert's rule.
const STOPPED_ON_PURPOSE = [0, 130, 143, 137];

const crashed = ref(false);

// Between two crashes of a restart loop the exit code reads 0, so look again each time the
// state changes, until there is a crash to ask about.
const stop = watch(() => container.state, lookForCrash, { immediate: true });
async function lookForCrash() {
  try {
    const res = await fetch(withBase(`/api/hosts/${container.host}/containers/${container.id}/inspect`));
    if (!res.ok) return;
    const { exitCode, oomKilled }: ContainerInspect = await res.json();
    if (!oomKilled && STOPPED_ON_PURPOSE.includes(exitCode)) return;
    crashed.value = true;
    stop();
  } catch {
    // Unknown exit: nothing to offer.
  }
}

async function askWhy() {
  try {
    await linkToAsk("crash", { container, question: t("cloud.ask.crash-question") });
  } catch {
    showToast({ type: "error", message: t("error.something-went-wrong") });
  }
}
</script>
