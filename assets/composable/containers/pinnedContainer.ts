import type { Container } from "@/models/Container";
import { appKey } from "@/models/appKey";
import { pinnedContainers } from "@/composable/app/storage";

type Pinnable = Pick<Container, "name" | "pinKey">;

// A pin saved before pinKey existed is a bare name, so it still matches by name.
/** Whether an app is pinned, given its containers. */
export const isAppPinned = (pins: Set<string>, containers: Pinnable[]) =>
  containers.some((c) => pins.has(c.pinKey) || pins.has(c.name));

/** The sidebar pin of the app a container belongs to, as a writable flag. */
export function usePinnedContainer(container: MaybeRefOrGetter<Container>) {
  const store = useContainerStore();
  const containers = computed(() => {
    const own = toValue(container);
    return [own, ...(store.appByKey(appKey(own))?.all ?? [])];
  });
  return computed({
    get: () => isAppPinned(pinnedContainers.value, containers.value),
    set: (pinned) => {
      if (pinned) {
        pinnedContainers.value.add(toValue(container).pinKey);
        return;
      }
      // An old pin by the name of any copy would keep it pinned after unpinning.
      for (const { pinKey, name } of containers.value) {
        pinnedContainers.value.delete(pinKey);
        pinnedContainers.value.delete(name);
      }
    },
  });
}
