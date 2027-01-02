import { type Settings } from "@/stores/settings";
import { Host } from "@/stores/hosts";
import type { ContainerJson } from "@/types/Container";
import type { CloudConfig } from "@/types/notifications";

const text = document.querySelector("script#config__json")?.textContent || "{}";

export interface Config {
  version: string;
  base: string;
  maxLogs: number;
  hostname: string;
  mode: "server" | "swarm" | "k8s";
  hosts: Host[];
  // What the event stream lists first, without stats, so the page has something to
  // show before the stream answers. Absent when it was slow, long or incomplete.
  containers?: ContainerJson[];
  authProvider: "simple" | "none" | "forward-proxy" | "oidc";
  oauthProviders?: { name: string; loginUrl: string; icon: string }[];
  passwordLogin?: boolean;
  logoutUrl?: string;
  enableActions: boolean;
  enableUpdates: boolean;
  enableCleanup: boolean;
  // A user's action_filters, as label= entries ("key" or "key=value"). Actions
  // only show on containers that match them; absent means every container.
  actionLabels?: string[];
  enableShell: boolean;
  // Whether the shell answers on the hostname this page was loaded from. Without
  // auth the server refuses it on public names, see shellHostAllowed.
  shellHostAllowed?: boolean;
  enableDownload: boolean;
  enableNotifications: boolean;
  enableCloud: boolean;
  canLinkCloud: boolean;
  dataPersisted?: boolean;
  // Whether this user may add agents from the UI. Absent outside server mode.
  canAddHosts?: boolean;
  // --no-analytics: the page must not report usage.
  noAnalytics?: boolean;
  // Full id of the container this Dozzle runs in, absent when it cannot tell.
  selfContainerId?: string;
  cloudUrl: string;
  // Null when this instance is not linked. Inlined so the page does not spend a
  // round trip asking, since everything else cloud-shaped waits on `linked`.
  cloudConfig?: CloudConfig | null;
  disableAvatars: boolean;
  disableSetupWizard: boolean;
  releaseCheckMode: "automatic" | "manual";
  imageCheckMode: "automatic" | "manual" | "off";
  user?: {
    username: string;
    email: string;
    name: string;
  };
  profile?: Profile & { savedAt?: ProfileSavedAt };
}

export interface Profile {
  settings?: Settings;
  pinned?: Set<string>;
  visibleKeys?: Map<string, Map<string[], boolean>>;
  releaseSeen?: string;
  collapsedGroups?: Set<string>;
  collapsedHostGroups?: Set<string>;
  pinnedHosts?: Set<string>;
  cloudWelcomeShown?: boolean;
  dismissedImageUpdates?: Set<string>;
  dismissedLinkHint?: boolean;
  dismissedHomeAsk?: boolean;
  lastSeenAlertTs?: number;
  setupSeen?: boolean;
}

/** When each profile key was last saved, in milliseconds. */
export type ProfileSavedAt = Partial<Record<keyof Profile, number>>;

const pageConfig = JSON.parse(text);

const config: Config = {
  maxLogs: 400,
  version: "v0.0.0",
  hosts: [],
  // The login page ships a config without the authorized keys, and unit tests
  // render components with no injected config at all.
  cloudUrl: "https://cloud.dozzle.dev",
  ...pageConfig,
};

export default Object.freeze(config);

export const withBase = (path: string) => `${config.base}${path}`;
