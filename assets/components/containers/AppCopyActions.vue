<template>
  <NavItem
    v-for="action in actions"
    :key="action"
    :label="$t(`toolbar.${action}${shift && action !== 'start' ? '-now' : ''}`)"
    class="ps-9!"
    :disabled="actionStates.stop || actionStates.start || actionStates.restart"
    :data-testid="`copy-${action}`"
    @click="action === 'start' ? start() : ask(action, $event)"
  >
    <template #icon><component :is="icons[action]" class="size-4" /></template>
  </NavItem>
  <ContainerActionConfirm v-model:plan="pending" skip-hint @confirm="confirm" />
</template>

<script lang="ts" setup>
import type { Container } from "@/models/Container";
import type { BulkAction } from "@/composable/containers/bulkContainerActions";
import CarbonRestart from "~icons/carbon/restart";
import CarbonStopFilledAlt from "~icons/carbon/stop-filled-alt";
import CarbonPlay from "~icons/carbon/play";

// The rows that open under one copy in the app's menu.
const { container, actions } = defineProps<{ container: Container; actions: BulkAction[] }>();

const { actionStates, pending, ask, confirm, start } = useContainerActions(toRef(() => container));
// Shift+click skips the confirm, so the row says so while shift is down.
const shift = useKeyModifier("Shift");
const icons = { restart: CarbonRestart, stop: CarbonStopFilledAlt, start: CarbonPlay };
</script>
