import { Container } from "@/models/Container";
import type { ContainerJson } from "@/types/Container";
import type { Dispatcher, NotificationRule, PreviewResult } from "@/types/notifications";
import { createContainerHints } from "@/composable/editor/exprEditor";
import { ComplexLogEntry, SimpleLogEntry, type JSONObject, type LogEntry } from "@/models/LogEntry";
import { messageKeyOf, similarSearch, similarSource } from "@/composable/logs/similarSearch";
import { htmlToText } from "@/composable/logs/viewContext";

export type AlertType = "log" | "metric" | "event";

// Seconds. Metric cooldowns are clamped to an hour by the backend; log rules are not.
export const COOLDOWN_STOPS = [0, 10, 30, 60, 300, 900, 1800, 3600];
export const LOG_COOLDOWN_STOPS = [...COOLDOWN_STOPS, 7200, 10800, 21600];
export const SAMPLE_WINDOW_STOPS = [15, 30, 45, 60, 120, 180, 240, 300];

export interface AlertPrefill {
  name?: string;
  alertType?: AlertType;
  containerExpression?: string;
  logExpression?: string;
  metricExpression?: string;
  eventExpression?: string;
  cooldown?: number;
  sampleWindow?: number;
  immediate?: boolean;
  dispatcherId?: number;
}

export interface AlertFormOptions {
  close?: () => void;
  onCreated?: () => void;
  alert?: NotificationRule;
  prefill?: AlertPrefill;
}

export interface ContainerResult {
  error?: string;
  containers?: Container[];
}

/**
 * What an alert written from one container should match. A k8s pod and a Swarm task
 * are renamed on every run or redeploy, so matching the name would only ever catch
 * the one that is already on screen. Those key on what outlives them instead.
 */
export function alertTargetFor(container: Pick<Container, "name" | "labels">): { name: string; expression: string } {
  const { labels } = container;
  const q = (value: string) => JSON.stringify(value);

  const workload = labels["@k8s.workload.name"];
  if (workload) {
    // The pod part changes every run; the container part does not, and keeps the
    // alert off the pod's sidecars.
    const containerName = container.name.slice(container.name.lastIndexOf("/") + 1);
    // A dev.dozzle.name has no pod part, and stays the same across rollouts.
    const nameMatch =
      containerName === container.name ? `name == ${q(containerName)}` : `name endsWith ${q("/" + containerName)}`;
    return {
      name: `${labels["@k8s.workload.kind"] ?? "workload"}/${workload}`,
      expression: [
        `labels["@k8s.namespace"] == ${q(labels["@k8s.namespace"] ?? "")}`,
        // A Deployment and a CronJob may share a name in one namespace.
        `labels["@k8s.workload.kind"] == ${q(labels["@k8s.workload.kind"] ?? "")}`,
        `labels["@k8s.workload.name"] == ${q(workload)}`,
        nameMatch,
      ].join(" && "),
    };
  }

  const service = labels["com.docker.swarm.service.name"];
  if (service) {
    return { name: service, expression: `labels["com.docker.swarm.service.name"] == ${q(service)}` };
  }

  return { name: container.name, expression: `name contains ${q(container.name)}` };
}

/** An alert for one error coming back, not for every error its container logs. */
export function alertForError(
  container: Pick<Container, "name" | "labels">,
  entry: LogEntry<string | JSONObject>,
): AlertPrefill {
  const target = alertTargetFor(container);
  const source = similarSource(entry);
  // A plain line keeps its raw text; the other kinds reach the browser HTML-escaped,
  // and the rule is matched against what the container wrote.
  const text = source && (entry instanceof SimpleLogEntry ? source.text : htmlToText(source.text));
  // The longest part that never changes, without the separator that led up to the part that does.
  const phrase = text && similarSearch(text)?.phrase.replace(/[\s:=,;([{"'-]+$/, "");
  const key = entry instanceof ComplexLogEntry ? messageKeyOf(entry.unfilteredMessage) : undefined;
  const field = key ? (/^\w+$/.test(key) ? `message.${key}` : `message[${JSON.stringify(key)}]`) : "message";
  const level = `level == ${JSON.stringify(entry.level)}`;
  return {
    name: `${target.name}: ${phrase ? phrase.slice(0, 60) : entry.level}`,
    containerExpression: target.expression,
    logExpression: phrase ? `${level} && ${field} contains ${JSON.stringify(phrase)}` : level,
    // It repeats by definition, so once an hour rather than once a line.
    cooldown: 3600,
  };
}

/** What is still missing before the alert can be saved, in the order the form asks for it. */
export type SaveBlocker = "container-expression" | "condition" | "destination" | "name";

export function useAlertForm(options: AlertFormOptions) {
  const isEditing = computed(() => !!options.alert);
  const alertName = ref(options.alert?.name ?? options.prefill?.name ?? "");
  const containerExpression = ref(options.alert?.containerExpression ?? options.prefill?.containerExpression ?? "");
  const dispatcherId = ref(options.alert?.dispatcher?.id ?? options.prefill?.dispatcherId ?? -1);
  const isSaving = ref(false);
  const saveError = ref<string | null>(null);

  // Destinations (cloud dispatcher with id=0 is included by the backend when configured)
  const destinations = ref<Dispatcher[]>([]);
  async function fetchDestinations() {
    const res = await fetch(withBase("/api/notifications/dispatchers"));
    destinations.value = await res.json();
  }
  onMounted(async () => {
    await fetchDestinations();
    // With exactly one destination there is nothing to choose, so don't make the user choose it.
    if (dispatcherId.value < 0 && destinations.value.length === 1) {
      dispatcherId.value = destinations.value[0].id;
    }
  });
  const selectedDestination = computed(() => destinations.value.find((d) => d.id === dispatcherId.value));

  // Container store for autocomplete
  const containerStore = useContainerStore();
  const { containers } = storeToRefs(containerStore);
  const containerNames = computed(() => [
    ...new Set(containers.value.filter((c) => c.state === "running").map((c) => c.name)),
  ]);
  const imageNames = computed(() => [...new Set(containers.value.map((c) => c.image))]);
  const hostNames = computed(() => [...new Set(containers.value.map((c) => c.host))]);

  // Container validation
  const containerResult = ref<ContainerResult | null>(null);
  const isLoading = ref(false);

  const containerHints = () => createContainerHints(containerNames.value, imageNames.value, hostNames.value);

  const baseCanSave = computed(
    () =>
      alertName.value.trim() &&
      containerExpression.value.trim() &&
      dispatcherId.value >= 0 &&
      !containerResult.value?.error &&
      !isSaving.value,
  );

  async function saveAlert(typeSpecificFields: Record<string, unknown>) {
    isSaving.value = true;
    saveError.value = null;
    try {
      const input = {
        name: alertName.value.trim(),
        containerExpression: containerExpression.value,
        dispatcherId: dispatcherId.value,
        enabled: options.alert?.enabled ?? true,
        ...typeSpecificFields,
      };
      const url = isEditing.value
        ? withBase(`/api/notifications/rules/${options.alert!.id}`)
        : withBase("/api/notifications/rules");
      const res = await fetch(url, {
        method: isEditing.value ? "PUT" : "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(input),
      });
      if (!res.ok) {
        const data = await res.json();
        throw new Error(data.error || "Failed to save alert");
      }
      options.onCreated?.();
      options.close?.();
    } catch (e) {
      saveError.value = e instanceof Error ? e.message : "Failed to save alert";
    } finally {
      isSaving.value = false;
    }
  }

  async function validatePreview(extraFields: Record<string, unknown> = {}) {
    if (!containerExpression.value && !Object.values(extraFields).some(Boolean)) {
      containerResult.value = null;
      return { data: null };
    }

    isLoading.value = true;
    try {
      const res = await fetch(withBase("/api/notifications/preview"), {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          containerExpression: containerExpression.value,
          ...extraFields,
        }),
      });
      if (!res.ok) {
        const errData = await res.json();
        throw new Error(errData.error || "Preview failed");
      }
      const text = await res.text();
      const data: PreviewResult = JSON.parse(text);
      // Only the lines: a container's numbers are calculated with, which a LoggedNumber breaks.
      if (data.matchedLogs) data.matchedLogs = parseLogJson(text).matchedLogs;
      containerResult.value = containerExpression.value
        ? {
            error: data.containerError ?? undefined,
            containers: data.matchedContainers?.map((c) => Container.fromJSON(c as ContainerJson)),
          }
        : null;
      return { data };
    } catch (e) {
      containerResult.value = { error: e instanceof Error ? e.message : "Unknown error" };
      return { data: null };
    } finally {
      isLoading.value = false;
    }
  }

  return {
    isEditing,
    alertName,
    containerExpression,
    dispatcherId,
    destinations,
    fetchDestinations,
    selectedDestination,
    containerResult,
    containerHints,
    isLoading,
    isSaving,
    saveError,
    baseCanSave,
    saveAlert,
    validatePreview,
  };
}
