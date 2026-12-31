import type { LogContext } from "./logContext";
import type { LogHistogram } from "./logHistogram";
import type { RemovedContainer } from "@/types/generated/container";

/** What an app's page holds on to while its log is opened on one moment after another. */
export type AppPage = {
  /** The lines over everything available. Undefined while counting. */
  volume: Ref<LogHistogram | undefined>;
  /** Nothing can count them. */
  hidden: Ref<boolean>;
  /** What the counts go up to. */
  now: Ref<Date>;
  past: Ref<RemovedContainer[]>;
  /** When the removed containers first logged, which only Dozzle Cloud knows. */
  starts: Ref<Map<string, number> | undefined>;
  filters?: Pick<LogContext, "streamConfig" | "levels">;
};

export const appPageKey = Symbol("appPage") as InjectionKey<AppPage>;
