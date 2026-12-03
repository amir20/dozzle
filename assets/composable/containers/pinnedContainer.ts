import type { Container } from "@/models/Container";
import { pinnedContainers } from "@/composable/app/storage";

type Pinnable = Pick<Container, "name" | "pinKey">;

// A pin saved before pinKey existed is a bare name, so it still matches by name.
export const isContainerPinned = (pins: Set<string>, container: Pinnable) =>
  pins.has(container.pinKey) || pins.has(container.name);

/** The sidebar pin for one container, as a writable flag. */
export function usePinnedContainer(container: MaybeRefOrGetter<Pinnable>) {
  return computed({
    get: () => isContainerPinned(pinnedContainers.value, toValue(container)),
    set: (pinned) => {
      const { pinKey, name } = toValue(container);
      if (pinned) {
        pinnedContainers.value.add(pinKey);
      } else {
        // Both, or an old name pin would keep it pinned after unpinning.
        pinnedContainers.value.delete(pinKey);
        pinnedContainers.value.delete(name);
      }
    },
  });
}
