<template>
  <!--
    Every meter the plan actually caps, in one block, with the billing period stated
    once underneath rather than repeated under each bar.

    Every meter past events is guarded: an instance can be pointed at a cloud that has
    not shipped it yet, and a meter reading 0 / 0 would claim the account had no
    agent chats left rather than admitting the number is unknown. Hosts are sent only
    by a plan that caps them, so a paid plan never draws that meter.

    The `row` variant lays the same meters side by side and drops the percentage line
    under each bar. Four meters sit two by two until the pane is wide enough for one
    line, so no label is cut short. On a settings pane that runs the width
    of the page, stacked meters cost a screenful for numbers that fit on one line.
  -->
  <div :class="row ? 'flex flex-col gap-2' : compact ? 'flex flex-col gap-3' : 'flex flex-col gap-4'">
    <div
      :class="
        row
          ? ['grid gap-x-8 gap-y-3', usage.hosts_limit ? '@xl:grid-cols-2 @4xl:grid-cols-4' : '@xl:grid-cols-3']
          : compact
            ? 'flex flex-col gap-3'
            : 'flex flex-col gap-4'
      "
    >
      <UsageMeter
        :label="$t('cloud.usage')"
        :used="usage.events_used"
        :limit="usage.events_limit"
        :compact="compact"
        :hide-percent="row"
      />
      <UsageMeter
        v-if="usage.agent_messages_limit"
        :label="$t('cloud.usage-agent-messages')"
        :used="usage.agent_messages_used ?? 0"
        :limit="usage.agent_messages_limit"
        :compact="compact"
        :hide-percent="row"
      />
      <UsageMeter
        v-if="usage.log_bytes_limit"
        :label="$t('cloud.usage-log-bytes')"
        :used="usage.log_bytes_used ?? 0"
        :limit="usage.log_bytes_limit"
        unit="bytes"
        :compact="compact"
        :hide-percent="row"
      />
      <UsageMeter
        v-if="usage.hosts_limit"
        :label="$t('cloud.usage-hosts')"
        :used="usage.hosts_used ?? 0"
        :limit="usage.hosts_limit"
        :compact="compact"
        :hide-percent="row"
      />
    </div>
    <div
      v-if="usage.period"
      class="text-base-content/40 font-mono"
      :class="[compact ? 'text-[0.6875rem]' : 'text-xs', row ? 'text-end' : '']"
    >
      {{ usage.period }}
    </div>
  </div>
</template>

<script lang="ts" setup>
import type { CloudStatus } from "@/types/notifications";

defineProps<{ usage: CloudStatus["usage"]; compact?: boolean; row?: boolean }>();
</script>
