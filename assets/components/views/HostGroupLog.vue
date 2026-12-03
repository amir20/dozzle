<template>
  <NotFound v-if="groupHosts.length === 0" :title="$t('error.host-group-not-found', { name: isolate(name) })">
    <template #icon><ph:computer-tower class="size-5" /></template>
  </NotFound>
  <ScrollableView :scrollable="scrollable" v-else>
    <template #header>
      <div class="@container mx-2 flex items-center gap-2 md:ms-4">
        <div class="flex flex-1 items-center gap-1.5 truncate md:gap-2">
          <ph:computer-tower />
          <div class="inline-flex font-mono text-sm">
            <div class="font-semibold">{{ name }}</div>
          </div>
          <Tag class="font-mono max-md:hidden" size="small">
            {{ $t("label.host-count", groupHosts.length) }}
          </Tag>
          <Tag class="font-mono max-md:hidden" size="small">
            {{ $t("label.container", containers.length) }}
          </Tag>
        </div>
        <MultiContainerStat class="ms-auto" :containers="containers" />
        <LogFilterMenu v-if="!isMobile" />
        <MultiContainerActionToolbar class="max-md:hidden" :name="name" @clear="viewer?.clear()" />
      </div>
    </template>
    <template #default>
      <ViewerWithSource
        ref="viewer"
        :stream-source="useHostGroupStream"
        :entity="groupRef"
        :visible-keys="visibleKeys"
      />
    </template>
  </ScrollableView>
</template>

<script lang="ts" setup>
import ViewerWithSource from "@/components/logs/ViewerWithSource.vue";
import { useHostGroupStream } from "@/composable/logs/eventStreams";
import { ComponentExposed } from "vue-component-type-helpers";

const { name, scrollable = false } = defineProps<{
  name: string;
  scrollable?: boolean;
}>();

const { hosts } = useHosts();
const store = useContainerStore();
const { containersByHost } = storeToRefs(store);

const groupHosts = computed(() => Object.values(hosts.value).filter((h) => h.group === name));
const groupRef = computed(() => ({ name }));
const visibleKeys = useVisibleKeysByContainer();

const containers = computed(() =>
  groupHosts.value.flatMap((h) => containersByHost.value?.[h.id]?.filter((c) => c.state === "running") ?? []),
);

const viewer = useTemplateRef<ComponentExposed<typeof ViewerWithSource>>("viewer");
provideLoggingContext(containers, { showContainerName: true, showHostname: true });
</script>
