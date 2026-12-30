import { DeployLogEntry, ReplacedLogEntry, type LogEntry, type LogMessage } from "@/models/LogEntry";
import type { App } from "@/models/appKey";
import type { Container } from "@/models/Container";
import { updateLabels } from "@/models/ContainerUpdate";
import { isStreamLog } from "@/composable/cloud/alertMerger";

const digest = (image: string) => (image.includes("@") ? image : undefined);

/**
 * Adds a row where the log goes from a container the app has replaced to a newer one.
 * An update marker for that container already says it. Built from the lines on screen,
 * so it moves up with the container's first line as older ones load.
 */
export function markReplaced(messages: LogEntry<LogMessage>[], app: App): LogEntry<LogMessage>[] {
  const current = new Set(app.copies.map((c) => c.id));
  if (app.all.every((c) => current.has(c.id))) return messages;

  const byId = new Map(app.all.map((c) => [c.id, c]));
  const seen = new Set(messages.filter((m) => m instanceof DeployLogEntry).map((m) => m.containerID));
  let replaced: Container | undefined;
  return messages.flatMap((entry) => {
    const container = byId.get(entry.containerID);
    if (!container || !isStreamLog(entry)) return [entry];
    const before = replaced;
    if (!current.has(container.id) && !(before && before.created >= container.created)) replaced = container;
    if (seen.has(container.id)) return [entry];
    seen.add(container.id);
    if (!before || before.created >= container.created) return [entry];
    const { from, to } = updateLabels({
      fromRef: before.image,
      fromDigest: digest(before.image),
      imageRef: container.image,
      toDigest: digest(container.image),
    });
    return [new ReplacedLogEntry(entry, from, to), entry];
  });
}
