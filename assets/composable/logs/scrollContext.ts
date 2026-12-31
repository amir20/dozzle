type ScrollContext = {
  paused: boolean;
  progress: number;
  /** Whether anything actually computes `progress`. Only a single-container
   * view can place a log on its container's lifetime, so merged, stack, host
   * and group views leave this false and the readout hides the position. */
  available: boolean;
  currentDate: Date;
  /** The times of the first and last line on screen, in any view. */
  visible: { from: Date; to: Date } | undefined;
  /** The lines Dozzle Cloud kept that are loaded, oldest first. Every one back to the first is here. */
  stored: { at: number; error: boolean }[];
  /** The rows in the log that say a container was replaced. */
  replaced: { by: string; at: number; from: string; to: string }[];
};

// export for testing
export const scrollContextKey = Symbol("scrollContext") as InjectionKey<ScrollContext>;

export const provideScrollContext = () => {
  const context = defaultValue();
  provide(scrollContextKey, context);
  return context;
};

export const useScrollContext = () => {
  const context = inject(scrollContextKey, defaultValue());
  return toRefs(context);
};

function defaultValue() {
  return reactive({
    paused: false,
    progress: 1,
    available: false,
    currentDate: new Date(),
    visible: undefined as ScrollContext["visible"],
    stored: [] as ScrollContext["stored"],
    replaced: [] as ScrollContext["replaced"],
  });
}
