// What a drawer shows is loaded when it opens, not with the first page.
export const ContainerUpdatesDrawer = defineAsyncComponent(
  () => import("@/components/containers/ContainerUpdatesDrawer.vue"),
);
export const Terminal = defineAsyncComponent(() => import("@/components/containers/Terminal.vue"));
