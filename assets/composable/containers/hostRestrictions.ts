// An agent started with DOZZLE_ENABLE_ACTIONS or DOZZLE_ENABLE_SHELL set to false refuses those
// requests whatever the hub allows, and reports it when it connects. These
// combine the hub's settings with that report, per host.

const { hosts } = useHosts();

type Actionable = { host: string; labels: Record<string, string> };

export const actionsAllowedFor = (container: Actionable) =>
  !!config.enableActions && !hosts.value[container.host]?.actionsDisabled && matchesActionLabels(container.labels);

export const updatesAllowedFor = (container: Actionable) =>
  !!config.enableUpdates && !hosts.value[container.host]?.actionsDisabled && matchesActionLabels(container.labels);

export const cleanupAllowedOn = (hostId: string) => !!config.enableCleanup && !hosts.value[hostId]?.actionsDisabled;

// The server works out whether the shell answers on the name this page was
// loaded from (shellHostAllowed in internal/web/terminal.go), so the UI hides it
// rather than opening a terminal that closes with no reason.
export const shellAllowedOn = (hostId: string) =>
  !!config.enableShell && !!config.shellHostAllowed && !hosts.value[hostId]?.shellDisabled;
