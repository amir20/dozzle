import { Container } from "@/models/Container";
import { imageTag, shortDigest } from "@/models/ContainerUpdate";
import { checkOnly } from "@/composable/containers/updatePolicy";

export type ImageUpdateStatus =
  "up-to-date" | "update-available" | "pinned" | "not-checkable" | "auth-required" | "skipped" | "unknown";

export interface ImageUpdateResult {
  status: ImageUpdateStatus;
  image: string;
  localDigest?: string;
  remoteDigest?: string;
  checkedAt: string;
  reason?: string;
  // What the running and the newer image declare in
  // org.opencontainers.image.version (or a plain "version" label). Only set
  // for an available update, and either may be missing.
  currentVersion?: string;
  latestVersion?: string;
  // Why an available update has no latestVersion.
  versionReason?: ImageVersionReason;
  // When Dozzle first saw an available update. Only set while the schedule makes updates wait.
  firstSeen?: string;
}

export type ImageVersionReason = "undeclared" | "rate-limited" | "auth" | "failed";

// Results are shared across every consumer of a container so the toolbar and
// the notification agree, and so a container is only fetched once no matter
// how many components ask about it.
// The updates found last time are there from the start: the home page lists them above everything
// else, and would push it all down once the check is in.
type Checked = { host: string; id: string; result: ImageUpdateResult };
const lastFound = useLocalStorage<Checked[]>("DOZZLE_IMAGE_UPDATES", []);
const results = reactive(new Map(lastFound.value.map(({ host, id, result }) => [`${host}/${id}`, result])));
const checkingKeys = reactive(new Set<string>());
const inflight = new Map<string, Promise<void>>();

// Guards the notification so navigating back to a container does not re-fire
// it for an update the user has already seen this session.
const notified = new Set<string>();

// Containers come and go, and nothing else removes these entries, so a long
// session on a busy host would grow them without limit. Sized so a
// dashboard-wide check on a big install still fits in one pass.
const MAX_TRACKED = 1000;

function trim(collection: Map<string, unknown> | Set<string>) {
  const excess = collection.size - MAX_TRACKED;
  if (excess <= 0) return;

  // Insertion order, so this drops the least recently added keys first.
  for (const key of [...collection.keys()].slice(0, excess)) {
    collection.delete(key);
  }
}

// A result older than this is re-checked when the container is viewed again,
// so a tab left open for days does not keep reporting a stale answer.
const STALE_AFTER = 30 * 60 * 1000;

// Dozzle updating itself goes away mid-update, so its own container is a special
// case: the page waits for the replacement instead of reporting success.
// Only the container this browser is talking to counts: a Dozzle agent
// on a remote host is an ordinary container that updates over RPC like any
// other, and a swarm service is recreated by the orchestrator rather than by
// the process itself.
//
// Matched by container id, the same way the backend decides to self-update, so
// a renamed image still counts and a second Dozzle on the host does not.
export function isSelf(container: Container) {
  const self = config.selfContainerId;
  if (!self || container.id.length < 12 || !self.startsWith(container.id)) return false;
  if (container.isSwarm) return false;

  return config.hosts.find((host) => host.id === container.host)?.type === "local";
}

// Without selfContainerId (Podman, for one) the backend cannot tell its own
// container apart and refuses to update anything that looks like Dozzle, so the
// button is not offered there.
function mayBeSelf(container: Container) {
  if (config.selfContainerId || container.isSwarm) return false;
  if (!container.image.includes("amir20/dozzle")) return false;
  return config.hosts.find((host) => host.id === container.host)?.type === "local";
}

// Same rule as the backend's Updatable: a stopped standalone container is still
// checked, so it shows that an update is waiting, but an exited swarm task is
// history the orchestrator already replaced.
function offerable(container: Container) {
  if (container.state === "deleted") return false;
  return !container.isSwarm || container.state === "running";
}

/**
 * Whether update awareness shows at all: the dashboard count, the row dots, the
 * announcements row, the palette and the drawer. Seeing an update needs only the
 * check, so it does not wait on actions; acting on one is `canUpdate` and
 * `updatesAllowedFor`, which also honours an agent with actions disabled and
 * the user's action_filters.
 */
export const updatesVisible = () => config.imageCheckMode !== "off" && config.mode !== "k8s";

/**
 * Whether Dozzle can update this container itself, whether or not an update is
 * waiting. Kubernetes rolls out images through the workload, so a single pod has
 * nothing to update, and a stopped container is never updated: it has to be
 * started first. One labelled dev.dozzle.update=check is updated outside Dozzle.
 * Shared by the toolbar and the command palette.
 */
export function canUpdate(container: Container) {
  return (
    updatesAllowedFor(container) &&
    config.mode !== "k8s" &&
    !mayBeSelf(container) &&
    offerable(container) &&
    container.state === "running" &&
    !checkOnly(container)
  );
}

/** The reference a container follows. A rolled back one runs from an image id and keeps its tag in a label. */
export const followedImage = (container: Container) =>
  (isImageId(container.image) && container.labels?.["dev.dozzle.self-update.image"]) || container.image;

// A bare image id, or a digest with no tag before it, has only its hash to go by.
export const tagOf = (ref: string) => (isImageId(ref) || /(^|\/)[^/:@]+@/.test(ref) ? shortDigest(ref) : imageTag(ref));

/** The version a container runs, as its page names it. */
export const runningVersion = (container: Container) =>
  results.get(keyOf(container))?.currentVersion ?? container.imageVersion ?? tagOf(followedImage(container));

/**
 * Whether Dozzle can move this container, or the service of a swarm task, to
 * another tag of its image.
 */
export function canUpdateToTag(container: Container) {
  return canUpdate(container) && !isImageId(followedImage(container));
}

// "1.0 → 1.1" for the notification, which is HTML. Image versions are
// arbitrary strings from a registry, so they are escaped. Reads the same as
// ImageUpdateVersions.
function versionsHtml(t: (key: string, values?: Record<string, unknown>) => string, result?: ImageUpdateResult) {
  if (!result?.latestVersion) {
    if (!result?.versionReason) return "";
    const reason = t(`updates.version.${result.versionReason}`);
    return `<span class="text-xs">${escapeHtml(t("updates.version.unknown", { reason }))}</span>`;
  }
  const latest = escapeHtml(result.latestVersion);
  let versions = latest;
  if (result.currentVersion === result.latestVersion) versions += ` (${escapeHtml(t("updates.version.rebuilt"))})`;
  else if (result.currentVersion) versions = `${escapeHtml(result.currentVersion)} &rarr; ${latest}`;
  return `<span class="font-mono text-xs">${versions}</span>`;
}

const checkingAll = ref(false);
let checkedAllAt = 0;

// Checks every container the dashboard can see in one request, filling the
// same results the per-container menu reads, so both always agree.
async function checkAll(force = false) {
  if (config.imageCheckMode === "off") return;
  if (!force && config.imageCheckMode !== "automatic") return;
  if (checkingAll.value) return;
  if (!force && Date.now() - checkedAllAt < STALE_AFTER) return;

  checkingAll.value = true;
  try {
    const response = await fetch(withBase(force ? "/api/image/check?force=true" : "/api/image/check"));
    if (!response.ok) return;
    const checks = (await response.json()) as Checked[];
    for (const { host, id, result } of checks) {
      results.set(`${host}/${id}`, result);
    }
    lastFound.value = checks.filter(({ result }) => result.status === "update-available").slice(-MAX_TRACKED);
    trim(results);
    checkedAllAt = Date.now();
  } catch {
    // Same as a single check: a failure leaves the dashboard quiet.
  } finally {
    checkingAll.value = false;
  }
}

const keyOf = (container: Pick<Container, "host" | "id">) => `${container.host}/${container.id}`;

// Identifies one specific update, so dismissing it stays dismissed until the
// image actually moves again.
const updateKeyOf = (result?: ImageUpdateResult) =>
  result?.remoteDigest ? `${result.image}@${result.remoteDigest}` : undefined;

/** Checks one container's image, sharing results with every other consumer. */
export async function checkImage(container: Container, force = false) {
  if (config.imageCheckMode === "off") return;
  if (!force && config.imageCheckMode !== "automatic") return;

  const currentKey = keyOf(container);
  const known = results.get(currentKey);
  const fresh = known && Date.now() - new Date(known.checkedAt).getTime() < STALE_AFTER;
  if (!force && (fresh || inflight.has(currentKey))) return;

  const request = (async () => {
    checkingKeys.add(currentKey);
    try {
      const url = `/api/hosts/${container.host}/containers/${container.id}/image/check`;
      const response = await fetch(withBase(force ? `${url}?force=true` : url));
      if (!response.ok) return;

      results.set(currentKey, (await response.json()) as ImageUpdateResult);
      trim(results);
    } catch {
      // A failed check is not worth surfacing; the menu simply stays quiet.
    } finally {
      checkingKeys.delete(currentKey);
      inflight.delete(currentKey);
    }
  })();

  inflight.set(currentKey, request);
  return request;
}

// What the dashboard lists as having an update: containers with a newer image
// that Dozzle is able to update itself once they run.
export const useImageUpdates = () => {
  const { removeToast } = useToast();

  const hasUpdate = (container: Container) =>
    offerable(container) && results.get(keyOf(container))?.status === "update-available" && !mayBeSelf(container);

  // The last check of a container, for lists that show every container's status.
  const resultFor = (container: Pick<Container, "host" | "id">) => results.get(keyOf(container));

  // Whether the user already said no to the update waiting for this container.
  const isDismissed = (container: Pick<Container, "host" | "id">) => {
    const updateKey = updateKeyOf(results.get(keyOf(container)));
    return !!updateKey && dismissedImageUpdates.value.has(updateKey);
  };

  function dismiss(container: Pick<Container, "host" | "id">) {
    const updateKey = updateKeyOf(results.get(keyOf(container)));
    if (updateKey) dismissedImageUpdates.value = new Set([...dismissedImageUpdates.value, updateKey]);
    // A notice already on screen has to go too, or it lingers with nothing to act on.
    removeToast(`image-update-${keyOf(container)}`);
  }

  return {
    checkAll,
    checking: readonly(checkingAll),
    hasUpdate,
    isSelf,
    resultFor,
    isDismissed,
    dismiss,
    check: checkImage,
  };
};

export const useImageUpdate = (container: Ref<Container>, historical: Ref<boolean> | boolean = false) => {
  const { t } = useI18n();
  const { showToast, removeToast } = useToast();
  const { update, actionStates } = useContainerActions(container);

  const isHistorical = computed(() => unref(historical));

  const key = computed(() => keyOf(container.value));
  const result = computed(() => results.get(key.value));
  const checking = computed(() => checkingKeys.has(key.value));

  function check(force = false) {
    // Historical logs describe a container that is gone; there is nothing to
    // update and nothing worth telling anyone about.
    if (isHistorical.value) return;
    return checkImage(container.value, force);
  }

  // Without this, a :latest container would alert on every visit.
  const updateKey = computed(() => updateKeyOf(result.value));

  const updateAvailable = computed(() => result.value?.status === "update-available");

  const dismissed = computed(() => !!updateKey.value && dismissedImageUpdates.value.has(updateKey.value));

  // The alert is informational, so it shows whether or not actions are on.
  // Results are shared, so a log of the past can find one the live page asked for.
  const showAlert = computed(() => !isHistorical.value && updateAvailable.value && !dismissed.value);

  const updatable = computed(() => canUpdate(container.value));

  // Dozzle's own standalone container replaces itself through a helper, so the
  // update waits for the new process and the menu also links the release notes.
  const selfContainer = computed(() => isSelf(container.value));

  const runUpdate = () => update({ self: selfContainer.value });

  function dismiss() {
    if (updateKey.value) {
      dismissedImageUpdates.value = new Set([...dismissedImageUpdates.value, updateKey.value]);
    }
    // Dismissing from the menu has to clear a notice that is already on
    // screen, otherwise it lingers with no way to act on it.
    removeToast(`image-update-${key.value}`);
  }

  watch(
    [key, showAlert, showImageUpdateAlert],
    () => {
      if (!showAlert.value || !showImageUpdateAlert.value || isHistorical.value) return;

      const notifyKey = `${key.value}@${result.value?.remoteDigest}`;
      if (notified.has(notifyKey)) return;
      notified.add(notifyKey);
      trim(notified);

      // The message explains what can be done about it, which differs by
      // whether Dozzle is allowed to act.
      // vue-i18n does not escape interpolated values and the notice is
      // rendered as HTML so it can carry a docs link. Image names are
      // arbitrary strings, in k8s especially.
      let message = t("alert.image-update.message", { image: escapeHtml(container.value.image) });
      const versions = versionsHtml(t, result.value);
      if (versions) message += `<br>${versions}`;
      // Kubernetes rolls images out through the workload, so turning actions
      // on would not give this pod an update button.
      if (!config.enableActions && config.mode !== "k8s") {
        message += " " + t("alert.image-update.enable-actions");
      }

      showToast({
        id: `image-update-${key.value}`,
        title: t("alert.image-update.title"),
        message,
        type: "info",
        action: updatable.value ? { label: t("toolbar.update"), handler: () => runUpdate() } : undefined,
        secondaryAction: { label: t("toolbar.dismiss-update"), handler: () => dismiss() },
      });
    },
    { immediate: true },
  );

  watch(key, () => check(), { immediate: true });

  return {
    result,
    checking,
    check,
    updateAvailable,
    showAlert,
    updatable,
    updating: toRef(actionStates, "update"),
    isSelf: selfContainer,
    update: runUpdate,
    dismissed,
    dismiss,
  };
};
