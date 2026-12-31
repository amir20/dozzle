import type { LogEntry, LogMessage } from "@/models/LogEntry";

export const AUTO_FILTER_INCLUDE_LABEL = "dev.dozzle.filter.include";
export const AUTO_FILTER_EXCLUDE_LABEL = "dev.dozzle.filter.exclude";

export type ContainerAutoFilter = {
  include?: RegExp;
  exclude?: RegExp;
};

function compile(pattern: string | undefined): RegExp | undefined {
  if (!pattern) return undefined;
  try {
    return new RegExp(pattern);
  } catch {
    return undefined;
  }
}

/** Reads the per-container log filters from its labels. Invalid patterns are ignored. */
export function parseContainerAutoFilter(labels?: Record<string, string>): ContainerAutoFilter | undefined {
  const include = compile(labels?.[AUTO_FILTER_INCLUDE_LABEL]);
  const exclude = compile(labels?.[AUTO_FILTER_EXCLUDE_LABEL]);
  return include || exclude ? { include, exclude } : undefined;
}

/** Include keeps matching lines when set; exclude always wins. */
export function autoFilterAllows(filter: ContainerAutoFilter, text: string): boolean {
  if (filter.include && !filter.include.test(text)) return false;
  return !filter.exclude?.test(text);
}

/** The raw line is the log text; grouped entries only have rendered fragments. */
export function autoFilterText(entry: LogEntry<LogMessage>): string {
  if (entry.rawMessage) return entry.rawMessage;
  return Array.isArray(entry.message) ? entry.message.join(" ") : JSON.stringify(entry.message);
}

/** Auto-filters active in the current view, keyed by container id. */
export function useContainerAutoFilters() {
  const { containers, containerAutoFilters } = useLoggingContext();
  const filters = computed(() => {
    const byContainer = new Map<string, ContainerAutoFilter>();
    for (const container of containers.value) {
      const filter = parseContainerAutoFilter(container.labels);
      if (filter) byContainer.set(container.id, filter);
    }
    return byContainer;
  });
  const count = computed(() => filters.value.size);
  return { filters, count, enabled: containerAutoFilters };
}
