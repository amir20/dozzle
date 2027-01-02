<template>
  <ul class="rounded-box border-base-content/10 bg-base-100 divide-base-content/10 divide-y overflow-hidden border">
    <li
      v-for="{ app, waiting } in updates.slice(0, FIRST)"
      :key="app.key"
      class="flex min-h-13 items-center gap-3 px-4 py-2"
      data-testid="update-waiting"
    >
      <ContainerIcon :state="waiting[0].state" :health="waiting[0].health" :slug="waiting[0].icon" class="size-6" />
      <span class="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-3">
        <router-link :to="appHref(app.path)" class="max-w-full truncate font-medium hover:underline">{{
          appLabel(app)
        }}</router-link>
        <ImageUpdateVersions class="max-w-full flex-wrap whitespace-nowrap" :result="resultFor(waiting[0])" />
      </span>
      <button
        v-if="waiting.some(canUpdate)"
        type="button"
        class="btn btn-sm shrink-0"
        :disabled="running"
        :aria-label="`${$t('toolbar.update')} ${appLabel(app)}`"
        @click="start(waiting.filter(canUpdate))"
      >
        <span v-if="waiting.some(inJob)" class="loading loading-spinner size-3.5"></span>
        {{ $t("toolbar.update") }}
      </button>
    </li>
    <li v-if="updates.length > FIRST">
      <button type="button" class="hover:bg-base-200/60 min-h-11 w-full px-4 text-start text-sm" @click="openAll">
        {{ $t("toolbar.show-all") }}
      </button>
    </li>
  </ul>
</template>

<script lang="ts" setup>
import type { Container } from "@/models/Container";
import { appHref, type App } from "@/models/appKey";
import { appLabel } from "@/models/appStatus";
import { canUpdate } from "@/composable/containers/imageUpdate";
import { isFinished } from "@/composable/containers/bulkUpdate";
import { ContainerUpdatesDrawer } from "@/components/shell/drawers";

// `waiting` are the copies of the app an update waits for, never empty.
const { updates } = defineProps<{ updates: { app: App; waiting: Container[] }[] }>();

// More would push the hosts and apps off the first screen; the drawer lists them all.
const FIRST = 3;

const { resultFor } = useImageUpdates();
const { job, running, start } = useBulkUpdate();
const inJob = ({ host, id }: Container) =>
  running.value && !!job.value?.items.some((i) => i.host === host && i.id === id && !isFinished(i.status));

const showDrawer = useDrawer();
const openAll = () => showDrawer(ContainerUpdatesDrawer, {}, "lg");
</script>
