import { useCloudSearchHandoff } from "@/composable/cloud/cloudLogSearch";

/**
 * What a container page shows once the id is no longer a live container: the
 * read-only Cloud view when Cloud can be asked, the local record's one line when
 * only this Dozzle remembers it, or nothing (the page's NotFound). Cloud is only
 * asked once the store is ready, so a live container's page never waits on it.
 */
export function useRemovedContainer(id: Ref<string>) {
  const store = useContainerStore();
  const { ready } = storeToRefs(store);
  const removed = store.removedById(id);
  const { available: cloud } = useCloudSearchHandoff();

  // An id Cloud had no lines for and this Dozzle never saw go is not known at all.
  const unknownToCloud = ref<string>();
  function onLoaded(found: boolean) {
    if (!found && !removed.value) unknownToCloud.value = id.value;
  }

  const removedMode = computed<"cloud" | "local" | undefined>(() => {
    if (!ready.value) return undefined;
    if (cloud.value && unknownToCloud.value !== id.value) return "cloud";
    if (removed.value) return "local";
    return undefined;
  });

  return { removed, removedMode, onLoaded };
}

// A removed name may carry what the live one drops: a swarm task id, or the rename
// compose (<id>_name) and a Dozzle update (name-dozzle-old-<id>) make before removing
// it, as renamedAway in removed_records.go.
const renamedAway = /\.[a-z0-9]{25}$|^[0-9a-f]{12}_|-dozzle-old-[0-9a-f]{12}$/g;

/** The name a removed container ran under, as the live one of the same workload shows it. */
export function baseContainerName(name: string) {
  return name.replace(renamedAway, "");
}
