<template>
  <ScrollableView :scrollable="scrollable" v-if="owner.name">
    <template #header>
      <div class="@container mx-2 flex items-center gap-2 md:ms-4">
        <div class="@container flex flex-1 items-center gap-1.5 md:gap-2">
          <ph:stack-simple />
          <div class="font-mono text-sm font-semibold">{{ owner.kind }}/{{ owner.name }}</div>
          <ContainerDropdown :containers="owner.containers">
            {{ $t("label.container", owner.containers.length) }}
          </ContainerDropdown>
        </div>
        <MultiContainerStat class="ms-auto" :containers="owner.containers" />
        <LogFilterMenu v-if="!isMobile" />
        <MultiContainerActionToolbar
          class="max-md:hidden"
          :name="owner.name"
          :workload="workload"
          @clear="viewer?.clear()"
        />
      </div>
    </template>
    <template #default>
      <ViewerWithSource ref="viewer" :stream-source="useOwnerStream" :entity="owner" :visible-keys="visibleKeys" />
    </template>
  </ScrollableView>
</template>

<script lang="ts" setup>
import { K8sOwner } from "@/stores/k8s";
import ViewerWithSource from "@/components/logs/ViewerWithSource.vue";
import { ComponentExposed } from "vue-component-type-helpers";

const { owner, scrollable = false } = defineProps<{
  scrollable?: boolean;
  owner: K8sOwner;
}>();

const viewer = ref<ComponentExposed<typeof ViewerWithSource>>();
const workload = computed(() => rolloutWorkload(owner.namespaceName, owner.kind, owner.name, owner.containers));

provideLoggingContext(
  toRef(() => owner.containers),
  { showContainerName: true, showHostname: false },
);
const visibleKeys = useVisibleKeysByContainer();
</script>
