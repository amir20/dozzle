import { Container } from "@/models/Container";
import { Level } from "@/models/LogEntry";
import { momentOf, type TimeRange } from "./timeRange";
import { baseContainerName } from "@/composable/containers/baseContainerName";

export type LogContext = {
  streamConfig: { stdout: boolean; stderr: boolean };
  containers: Container[];
  /** `cloud` while the lines come from Dozzle Cloud. */
  loadingMore: boolean | "cloud";
  hasComplexLogs: boolean;
  levels: Set<Level>;
  showContainerName: boolean;
  showHostname: boolean;
  // Prefix every container in the view shares, dropped from the name tag.
  namePrefix: string;
  // All of it is one app's: its version tells lines apart, its name does not.
  oneApp: boolean;
  // See swappingNames.
  swapping: ReadonlyMap<string, string>;
  historical: boolean;
  // False while a view opened on a moment in the past has not read on to now yet.
  caughtUp: boolean;
  // The slice of the log the view was opened on. Only a route's own view has
  // one; a pinned column is always plain live.
  timeRange: TimeRange;
};

export const allLevels: Level[] = ["info", "debug", "warn", "error", "fatal", "trace", "unknown"];

// export for testing
export const loggingContextKey = Symbol("loggingContext") as InjectionKey<LogContext>;
const searchParams = new URLSearchParams(window.location.search);
const stdout = searchParams.has("stdout") ? searchParams.get("stdout") === "true" : true;
const stderr = searchParams.has("stderr") ? searchParams.get("stderr") === "true" : true;

export const provideLoggingContext = (
  containers: Ref<Container[]>,
  {
    showContainerName = false,
    showHostname = false,
    oneApp = false,
    historical = false,
    timeRange = { kind: "live" },
  }: {
    showContainerName?: boolean;
    showHostname?: boolean;
    oneApp?: MaybeRef<boolean>;
    historical?: boolean;
    timeRange?: MaybeRef<TimeRange>;
  } = {},
) => {
  const context = reactive({
    streamConfig: { stdout, stderr },
    containers,
    loadingMore: false,
    hasComplexLogs: false,
    levels: new Set<Level>(allLevels),
    showContainerName,
    showHostname,
    namePrefix: computed(() => sharedNamePrefix(containers.value)),
    oneApp,
    swapping: computed(() => swappingNames(containers.value)),
    historical,
    caughtUp: !momentOf(toValue(timeRange)),
    timeRange,
  });
  provide(loggingContextKey, context);
  // The view that provides it reads the filters back when it filters its own lines.
  return context;
};

/**
 * The `<project>-` or `<project>_` prefix to drop from container names in a merged
 * view, so `myapp-web-1` and `myapp-worker-1` read as `web-1` and `worker-1`. Only
 * when every container has the same compose/stack project and its name carries it.
 * The project is a fixed property of each container, so the prefix only changes if
 * a container from another project joins, never as lines stream in.
 */
export function sharedNamePrefix(containers: Container[]): string {
  if (containers.length < 2) return "";
  const namespace = containers[0].namespace;
  if (!namespace) return "";
  for (const separator of ["-", "_"]) {
    const prefix = namespace + separator;
    if (
      containers.every((c) => c.namespace === namespace && c.name.length > prefix.length && c.name.startsWith(prefix))
    )
      return prefix;
  }
  return "";
}

/**
 * The names two containers go by while an update swaps one version for the other, so that only the
 * version tells their lines apart. Each with what to show before the version: nothing when every
 * container in the view has that name.
 */
export function swappingNames(containers: Container[]): Map<string, string> {
  const byName = Map.groupBy(containers, (c) => baseContainerName(c.name));
  const prefix = sharedNamePrefix(containers);
  return new Map(
    [...byName]
      .filter(([, same]) => new Set(same.map(runningVersion)).size > 1)
      .map(([name]) => [name, byName.size > 1 ? `${name.slice(prefix.length)} ` : ""]),
  );
}

export const useLoggingContext = () => {
  const context = inject(
    loggingContextKey,
    reactive({
      streamConfig: { stdout: true, stderr: true },
      containers: [],
      loadingMore: false,
      hasComplexLogs: false,
      levels: new Set<Level>(allLevels),
      showContainerName: false,
      showHostname: false,
      namePrefix: "",
      oneApp: false,
      swapping: new Map(),
      historical: false,
      caughtUp: true,
      timeRange: { kind: "live" } as TimeRange,
    }),
  );

  return toRefs(context);
};

/**
 * The view's streams, search and levels as query params, what the server's logFilter
 * reads. Every request for this view's lines starts from these.
 */
export function useLogFilterParams() {
  const { streamConfig, levels } = useLoggingContext();
  const { appliedSearchFilter, inverseFilter } = useSearchFilter();
  return computed(() => {
    const params = new URLSearchParams();
    if (streamConfig.value.stdout) params.append("stdout", "1");
    if (streamConfig.value.stderr) params.append("stderr", "1");
    if (appliedSearchFilter.value) {
      params.append("filter", appliedSearchFilter.value);
      if (inverseFilter.value) params.append("inverse", "true");
    }
    for (const level of levels.value) params.append("levels", level);
    return params;
  });
}
