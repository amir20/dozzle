import { Container } from "@/models/Container";
import type { BulkPlan } from "@/composable/containers/bulkContainerActions";

type ContainerActions = "start" | "stop" | "restart";

// container.ErrNotRunning: the host refuses to update a container that is not
// running. Matched to show it translated.
export const NOT_RUNNING_ERROR = "start the container first";

/** An update error as people should read it: translated when it is a known one. */
export function updateErrorText(error: string | undefined, t: (key: string) => string) {
  if (!error) return undefined;
  return error === NOT_RUNNING_ERROR ? t("error.start-container-first") : error;
}

// One event of the update-progress stream, mirroring container.UpdateProgress.
export interface UpdateProgress {
  // verifying: the new container started and is being watched to stay up.
  // rolled-back: it did not, and the previous container was put back.
  status: "pulling" | "recreating" | "verifying" | "done" | "up-to-date" | "rolled-back" | "error";
  layer?: string;
  current?: number;
  total?: number;
  error?: string;
}

// Docker reports progress per layer, and layers keep appearing as the pull
// goes on. Summing what is known so far gives a percentage that only ever
// moves forward within a layer, which is close enough to be useful.
export function createPullProgress() {
  const layers = new Map<string, { current: number; total: number }>();
  // Returns the overall percentage, or undefined while nothing has a known size.
  return function add(event: UpdateProgress) {
    if (event.layer && event.total && event.total > 0) {
      layers.set(event.layer, { current: event.current ?? 0, total: event.total });
    }
    let current = 0;
    let total = 0;
    for (const layer of layers.values()) {
      current += layer.current;
      total += layer.total;
    }
    return total > 0 ? Math.min(100, (current / total) * 100) : undefined;
  };
}

// Reads the text/event-stream the update endpoints answer with
// (/containers/{id}/actions/update, /api/update/self and /api/updates).
export async function readUpdateProgress<T = UpdateProgress>(response: Response, onEvent: (event: T) => void) {
  const reader = response.body?.getReader();
  if (!reader) return;

  const decoder = new TextDecoder();
  let buffer = "";
  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) break;

      buffer += decoder.decode(value, { stream: true });
      const chunks = buffer.split("\n\n");
      buffer = chunks.pop() ?? "";

      for (const chunk of chunks) {
        const dataLine = chunk.split("\n").find((l) => l.startsWith("data: "));
        if (!dataLine) continue;
        onEvent(JSON.parse(dataLine.slice(6)) as T);
      }
    }
  } finally {
    // Rejects when the connection was cut, so it has to be waited for.
    await reader.cancel();
  }
}

// On k8s a restart deletes the whole pod, so the dialog names everything in it.
function podSiblings(container: Container): Container[] {
  if (config.mode !== "k8s") return [];
  const pod = container.id.slice(0, container.id.lastIndexOf(":") + 1);
  // A finished init container has nothing left to stop.
  return useContainerStore().containers.filter(
    (c) => c.id.startsWith(pod) && c.id !== container.id && (c.state === "running" || c.state === "restarting"),
  );
}

// Shared by every button that updates: a plain container has no guard on the server, and a
// second request would pull and recreate it at the same time.
const updating = reactive(new Set<string>());
const updateKey = (c: Pick<Container, "host" | "id">) => `${c.host}/${c.id}`;

export const useContainerActions = (container: Ref<Container>) => {
  const { showToast, updateToast, removeToast } = useToast();
  const { t } = useI18n();

  const actionStates = reactive({
    stop: false,
    restart: false,
    start: false,
    update: computed(() => updating.has(updateKey(container.value))),
  });

  async function actionHandler(action: ContainerActions, target = container.value) {
    const actionUrl = `/api/hosts/${target.host}/containers/${target.id}/actions/${action}`;

    const errors = {
      404: t("error.container-not-found"),
      500: t("error.unable-to-complete-action"),
      400: t("error.invalid-action"),
    } as Record<number, string>;

    const defaultError = t("error.something-went-wrong");
    const toastTitle = t("error.action-failed");

    actionStates[action] = true;

    try {
      const response = await fetch(withBase(actionUrl), {
        method: "POST",
        headers: { "Content-Type": "application/json" },
      });
      if (!response.ok) {
        const message = errors[response.status] ?? defaultError;
        showToast({ type: "error", message, title: toastTitle });
      }
    } catch (error) {
      showToast({ type: "error", message: defaultError, title: toastTitle });
    }

    actionStates[action] = false;
  }

  // `self` is Dozzle's own container. "done" there means a helper container was
  // launched to replace it, so the page waits for the new one to answer instead
  // of reporting success while the old process is about to go away.
  // `tag` moves the container to another tag of its image.
  async function update({
    self = false,
    tag,
    target = container.value,
  }: { self?: boolean; tag?: string; target?: Container } = {}) {
    const key = updateKey(target);
    if (updating.has(key)) return;
    const updateUrl = `/api/hosts/${target.host}/containers/${target.id}/actions/update`;
    const toastId = "container-update";
    const pullProgress = createPullProgress();
    let restarting = false;

    updating.add(key);

    showToast(
      {
        id: toastId,
        title: t("toolbar.update"),
        message: tag ? t("toolbar.update-pulling-tag", { tag: escapeHtml(tag) }) : t("toolbar.update-pulling"),
        type: "info",
      },
      { once: true },
    );

    try {
      const response = await fetch(withBase(updateUrl), {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: tag && JSON.stringify({ tag }),
      });
      if (!response.ok) {
        removeToast(toastId);
        // 409: the container is not running, and a stopped container is never updated.
        const message = response.status === 409 ? t("error.start-container-first") : t("error.unable-to-update");
        showToast({ type: "error", message, title: t("error.update-failed") });
        return;
      }

      await readUpdateProgress(response, (data) => {
        if (data.status === "pulling") {
          if (data.layer && data.total && data.total > 0) {
            updateToast(toastId, { progress: pullProgress(data) });
          }
        } else if (data.status === "recreating") {
          // The pull is done; recreating cannot report progress, so the
          // bar goes away rather than sitting at an arbitrary value.
          updateToast(toastId, { message: t("toolbar.update-recreating"), progress: undefined });
        } else if (data.status === "verifying") {
          updateToast(toastId, { message: t("toolbar.update-verifying"), progress: undefined });
        } else if (data.status === "rolled-back") {
          removeToast(toastId);
          showToast({
            type: "warning",
            // Same as an error: the reason quotes the engine's own text.
            message: t("toolbar.update-rolled-back") + (data.error ? `<br>${escapeHtml(data.error)}` : ""),
            title: t("error.update-failed"),
          });
        } else if (data.status === "done" && self) {
          restarting = true;
          updateToast(toastId, { message: t("setup.update.restarting"), progress: undefined });
        } else if (data.status === "done" || data.status === "up-to-date") {
          removeToast(toastId);
          showToast(
            {
              title: t("toolbar.update"),
              message: t(`toolbar.update-${data.status}`),
              type: "info",
            },
            { expire: 3000 },
          );
        } else if (data.status === "error") {
          removeToast(toastId);
          showToast({
            type: "error",
            // Toasts render HTML, and pull errors carry the registry's own text.
            message: data.error ? escapeHtml(updateErrorText(data.error, t)!) : t("error.unknown-error"),
            title: t("error.update-failed"),
          });
        }
      });
    } catch (error) {
      removeToast(toastId);
      showToast({ type: "error", message: t("error.something-went-wrong"), title: t("error.update-failed") });
      restarting = false;
    } finally {
      updating.delete(key);
    }

    // The helper still has to start, rename and stop this container, so the old
    // process keeps answering for a while: only a reply after it went away counts.
    if (restarting && !(await useSetup().waitForRestart({ timeout: 180_000, mustGoDown: true }))) {
      removeToast(toastId);
      showToast({ type: "error", message: t("setup.restart.slow-body"), title: t("error.update-failed") });
    }
  }

  // Stop and restart take a service down, so a click asks first through the same
  // dialog the bulk actions use. Shift+click is the way past it.
  const pending = shallowRef<BulkPlan>();
  function ask(action: "stop" | "restart", event?: MouseEvent) {
    if (event?.shiftKey) return actionHandler(action);
    pending.value = { action, targets: [container.value, ...podSiblings(container.value)], skippedSelf: false };
  }
  // The container the dialog named: the view can move to another one while it is open.
  const confirm = (plan: BulkPlan) => actionHandler(plan.action, plan.targets[0]);

  return {
    actionStates,
    pending,
    ask,
    confirm,
    start: () => actionHandler("start"),
    stop: () => actionHandler("stop"),
    restart: () => actionHandler("restart"),
    update,
  };
};
