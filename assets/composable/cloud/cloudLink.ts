import { i18n } from "@/modules/i18n";

// Linking is a round trip through Dozzle Cloud that ends on /api/cloud/callback.
// The callback is a plain GET a cross-site page could also navigate to, so it
// only links when it carries back the state this browser was given (the server
// keeps it in a cookie, so any swarm node can finish). Every link button goes
// through here to fetch one first.
export async function startCloudLink(from: "cloud" | "notifications" | "setup" | "crash" | "log", keepAsked = false) {
  trackUsage("cloud.connect");
  // Linking from anywhere else is not about something asked and given up on earlier.
  if (!keepAsked) dropLinkAsk();
  const res = await fetch(withBase("/api/cloud/link"), { method: "POST" });
  if (!res.ok) throw new Error(`failed to start cloud link: ${res.status}`);
  const { state } = (await res.json()) as { state: string };

  const url = new URL(`${config.cloudUrl}/link`);
  url.searchParams.set("appUrl", `${window.location.origin}${withBase("/")}`);
  url.searchParams.set("from", from);
  url.searchParams.set("state", state);
  window.location.assign(url.toString());
}

/** For a plain link button, which has no place of its own to say that linking failed. */
export async function tryCloudLink(from: "cloud" | "notifications") {
  try {
    await startCloudLink(from);
  } catch {
    showCloudLinkFailed();
  }
}

export function showCloudLinkFailed() {
  const { t } = i18n.global;
  useToast().showToast({ type: "error", title: t("cloud.title"), message: t("setup.error.generic") });
}
