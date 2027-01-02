import type { RemovedContainer } from "@/types/generated/container";
import { Component, ComputedRef, Ref, ShallowRef } from "vue";
import type { CloudAlert, CloudEvent } from "@/composable/cloud/cloudAlerts";
import { flattenJSON } from "@/utils";
import ComplexLogItem from "@/components/logs/entries/ComplexLogItem.vue";
import SimpleLogItem from "@/components/logs/entries/SimpleLogItem.vue";
import GroupedLogItem from "@/components/logs/entries/GroupedLogItem.vue";
import ContainerEventLogItem from "@/components/logs/entries/ContainerEventLogItem.vue";
import SkippedEntriesLogItem from "@/components/logs/entries/SkippedEntriesLogItem.vue";
import LoadMoreLogItem from "@/components/logs/entries/LoadMoreLogItem.vue";
import RangeEdgeLogItem from "@/components/logs/entries/RangeEdgeLogItem.vue";
import AlertLogItem from "@/components/logs/entries/AlertLogItem.vue";
import CloudEventLogItem from "@/components/logs/entries/CloudEventLogItem.vue";
import DeployLogItem from "@/components/logs/entries/DeployLogItem.vue";
import LastVisitLogItem from "@/components/logs/entries/LastVisitLogItem.vue";
import ReplacedLogItem from "@/components/logs/entries/ReplacedLogItem.vue";
import type { ContainerUpdate, DeployVerdict } from "@/models/ContainerUpdate";

export type JSONValue = string | number | boolean | JSONObject | Array<JSONValue>;
export type JSONObject = { [x: string]: JSONValue };
export type Std = "stdout" | "stderr";
export type Position = "start" | "end" | "middle" | undefined;
export type LogMessage = string | string[] | JSONObject;
export type Level =
  "error" | "warn" | "warning" | "info" | "debug" | "trace" | "severe" | "critical" | "fatal" | "unknown";

// Generated from internal/container/types.go by tygo; see tygo.yaml.
import type { LogEvent, LogFragment, LogType } from "@/types/generated/container";
export type { LogEvent, LogFragment, LogType };

/**
 * The matched event behind a log line, when Cloud reports one. Attached to the
 * entry rather than rendered as its own row: the event IS this line, so a
 * separate marker would duplicate what is already on screen — and during a
 * storm would put one between every pair of lines.
 */
export interface MatchedEvent {
  /**
   * Whether Dozzle Cloud held the alert back. Always true today — only
   * suppressed events are badged, since a delivered one is represented by its
   * alert block — but kept explicit so the badge cannot silently start
   * claiming the wrong thing if that changes.
   */
  suppressed: boolean;
}

/**
 * Matched events live beside the entries rather than on them.
 *
 * They have to be ref-backed at all because entries are plain class instances
 * inside a shallowRef array — assigning a plain field mutates an object Vue
 * is not tracking, and the row never re-renders. Keeping the ref out here
 * rather than in a field leaves the entry's own shape untouched, which matters
 * because these objects get structurally snapshotted in tests.
 */
const matchedEvents = new WeakMap<LogEntry<LogMessage>, ShallowRef<MatchedEvent | undefined>>();

/**
 * What Dozzle Cloud's error memory knows about the pattern behind a line. Kept
 * beside the entry for the same reasons as matched events above.
 */
export interface PatternMemory {
  status: "new" | "louder" | "known" | "learning";
  /** The collapsed pattern, e.g. "connection refused to <IP4>:<N>". */
  pattern: string;
  /** Nanoseconds; absent when Cloud has never seen the pattern. */
  firstSeen?: number;
  daysSeen?: number;
  ratePerHour: number;
  usualRatePerHour: number;
}

const patternMemories = new WeakMap<LogEntry<LogMessage>, ShallowRef<PatternMemory | undefined>>();

export abstract class LogEntry<T extends LogMessage> {
  protected readonly _message: T;

  /** Read back from Dozzle Cloud, because the container that wrote it is gone. */
  declare public fromCloud?: boolean;

  /** The event Cloud matched on this line, once the alert loader reports it. */
  public get matchedEvent(): MatchedEvent | undefined {
    return matchedEventRef(this).value;
  }
  public set matchedEvent(event: MatchedEvent | undefined) {
    matchedEventRef(this).value = event;
  }

  /** Cloud's error memory for this line's pattern, once the loader reports it. */
  public get patternMemory(): PatternMemory | undefined {
    return patternMemoryRef(this).value;
  }
  public set patternMemory(memory: PatternMemory | undefined) {
    patternMemoryRef(this).value = memory;
  }
  constructor(
    message: T,
    public readonly containerID: string,
    public readonly id: number,
    public readonly date: Date,
    public readonly std: Std,
    public readonly rawMessage: string,
    public readonly level?: Level,
  ) {
    this._message = message;
  }

  public get message(): T {
    return this._message;
  }

  abstract getComponent(): Component;
}

export class SimpleLogEntry extends LogEntry<string> {
  constructor(
    message: string,
    containerID: string,
    id: number,
    date: Date,
    public readonly level: Level | undefined,
    public readonly std: Std,
    public readonly rawMessage: string,
    public readonly timestampPrefix: number = 0,
  ) {
    super(message, containerID, id, date, std, rawMessage, level);
  }
  getComponent(): Component {
    return SimpleLogItem;
  }
}

export class GroupedLogEntry extends LogEntry<string[]> {
  constructor(
    messages: string[],
    containerID: string,
    id: number,
    date: Date,
    public readonly level: Level | undefined,
    public readonly std: Std,
    /** Per line, see SimpleLogEntry.timestampPrefix. */
    public readonly timestampPrefixes: number[] = [],
  ) {
    super(messages as any, containerID, id, date, std, "", level);
  }

  public get message(): string[] {
    return this._message as unknown as string[];
  }

  getComponent(): Component {
    return GroupedLogItem;
  }
}

export class ComplexLogEntry extends LogEntry<JSONObject> {
  private readonly filteredMessage: ComputedRef<Record<string, any>>;

  constructor(
    message: JSONObject,
    containerID: string,
    id: number,
    date: Date,
    public readonly level: Level | undefined,
    public readonly std: Std,
    public readonly rawMessage: string,
    visibleKeys?: Ref<Map<string[], boolean>>,
  ) {
    super(message, containerID, id, date, std, rawMessage, level);
    if (visibleKeys) {
      this.filteredMessage = computed(() => {
        if (visibleKeys.value.size === 0) {
          return flattenJSON(message);
        } else {
          const flatJSON = flattenJSON(message);
          const filteredJSON: Record<string, any> = {};
          for (const [keys, enabled] of visibleKeys.value.entries()) {
            const key = keys.join(".");
            if (!enabled) {
              delete flatJSON[key];
              continue;
            }
            filteredJSON[key] = flatJSON[key];
            delete flatJSON[key];
          }
          return { ...filteredJSON, ...flatJSON };
        }
      });
    } else {
      this.filteredMessage = computed(() => flattenJSON(message));
    }
  }
  getComponent(): Component {
    return ComplexLogItem;
  }

  public get message(): Record<string, any> {
    return unref(this.filteredMessage);
  }

  public get unfilteredMessage(): JSONObject {
    return this._message;
  }

  static fromLogEvent(event: ComplexLogEntry, visibleKeys: Ref<Map<string[], boolean>>): ComplexLogEntry {
    const clone = new ComplexLogEntry(
      event._message,
      event.containerID,
      event.id,
      event.date,
      event.level,
      event.std,
      event.rawMessage,
      visibleKeys,
    );
    // The viewer re-clones every complex entry on each render, so the clone is
    // what actually reaches the row component. Matched events live in a WeakMap
    // keyed on the instance, so without carrying the ref across, a JSON log
    // could never show its badge — the entry the alert loader marked was thrown
    // away before it was drawn. Sharing the ref rather than copying the value
    // also keeps a badge that arrives after this clone was made.
    matchedEvents.set(clone, matchedEventRef(event));
    patternMemories.set(clone, patternMemoryRef(event));
    if (event.fromCloud) clone.fromCloud = true;
    return clone;
  }
}

export class ContainerEventLogEntry extends LogEntry<string> {
  constructor(
    message: string,
    containerID: string,
    date: Date,
    public readonly event: "container-stopped" | "container-started",
  ) {
    super(message, containerID, date.getTime(), date, "stderr", "unknown");
  }
  getComponent(): Component {
    return ContainerEventLogItem;
  }
}

/** Where an app's log goes from a container it replaced to a newer one, above that one's first line. */
export class ReplacedLogEntry extends LogEntry<string> {
  constructor(
    first: LogEntry<LogMessage>,
    public readonly from: string,
    public readonly to: string,
    /** The container it replaced. */
    public readonly before: { id: string; host: string; end?: number; removed?: RemovedContainer },
  ) {
    // Log ids are unsigned, so the negated one is free.
    super(`Container replaced: ${from} -> ${to}`, first.containerID, -first.id, first.date, "stderr", "");
  }
  getComponent(): Component {
    return ReplacedLogItem;
  }
}

/** Where the reader's last visit ended, above the first line written since. */
export class LastVisitLogEntry extends LogEntry<string> {
  constructor(
    public readonly since: Date,
    date: Date,
  ) {
    // There is only ever one, and log ids are unsigned.
    super("", "", -1, date, "stderr", "");
  }
  getComponent(): Component {
    return LastVisitLogItem;
  }
}

/**
 * The update that created the container: "1.4.1 → 1.4.2", at the top of the new
 * container's lines. Dozzle sends it on the stream from the updates it made; for an
 * update Dozzle no longer remembers (a restart since) Dozzle Cloud's record of it
 * stands in. Dozzle Cloud's verdict is filled in once it answers.
 */
export class DeployLogEntry extends LogEntry<string> {
  private readonly _verdict = shallowRef<DeployVerdict | undefined>();

  constructor(
    public readonly update: ContainerUpdate,
    date: Date,
  ) {
    // Keyed on the negated time: LogList needs a number unique among the rows,
    // and a container-started row can share the very millisecond the update
    // finished in. Log ids are unsigned hashes, so a negative one is free.
    super("", update.newId, -date.getTime(), date, "stderr", "");
  }

  /**
   * Names one update: the container it left running and when it finished. The
   * container alone is not enough, since a rollback leaves the old container
   * running again, under the same id as the update it undid.
   */
  static key(containerID: string, date: Date): string {
    return `${containerID}@${date.getTime()}`;
  }

  public get updateKey(): string {
    return DeployLogEntry.key(this.containerID, this.date);
  }

  getComponent(): Component {
    return DeployLogItem;
  }

  /** Dozzle Cloud's verdict on this update, once it answers. */
  public get verdict(): DeployVerdict | undefined {
    return this._verdict.value;
  }
  public set verdict(verdict: DeployVerdict | undefined) {
    this._verdict.value = verdict;
  }
}

/**
 * An alert from Dozzle Cloud, merged into the log stream at the point it fired.
 *
 * Cloud stores the FNV-32a hash of the line that triggered each alert — the
 * same id LogEvent.Id carries — so where that line is on screen the alert can
 * be spliced in directly after it rather than positioned by timestamp. Metric
 * and event alerts have no triggering line and carry logId 0, falling back to
 * their timestamp.
 *
 * An alert is an incident, not a single moment: Cloud folds follow-up batches
 * into the original alert, so one incident can have activity across many
 * windows. `isOrigin` distinguishes where it first fired from where it was
 * merely still firing.
 */
export class AlertLogEntry extends LogEntry<string> {
  constructor(
    public readonly alert: CloudAlert,
    date: Date,
  ) {
    // std/level feed the shared LogItem chrome. Alerts are not stream output,
    // but they are unmistakably not stdout either, and the level is the one
    // triage assigned.
    // Keyed on the anchor timestamp rather than the alert id: ids from Cloud
    // are opaque strings now, and LogList needs a number for its v-for key.
    // The anchor is unique per row here — one block per incident per window.
    super(alert.headline, alert.containerId, alert.ts, date, "stderr", alert.headline, alertLevel(alert.level));
  }

  getComponent(): Component {
    return AlertLogItem;
  }

  /**
   * Stable identity for dedupe across overlapping scroll windows. Keyed on the
   * ANCHOR as well as the alert: one incident legitimately marks every window
   * it was active in, and keying on the alert alone would let a follow-up anchor
   * loaded first swallow the origin loaded later.
   */
  public get anchorKey(): string {
    return `${this.alert.alertId}:${this.alert.ts}`;
  }
}

function alertLevel(level: string): Level {
  const known: Level[] = ["error", "warn", "warning", "info", "debug", "trace", "severe", "critical", "fatal"];
  return (known.find((l) => l === level) ?? "unknown") as Level;
}

/**
 * A metric or container-lifecycle notification Dozzle raised.
 *
 * Unlike a log event, there is no line in the stream to badge — the
 * notification *is* the event — so it gets a row of its own, positioned by
 * time. Only ones that were held back appear: anything that produced an alert
 * is already represented by the alert block.
 */
export class CloudEventLogEntry extends LogEntry<string> {
  constructor(
    public readonly event: CloudEvent,
    date: Date,
  ) {
    // Keyed on the nanosecond timestamp, not date.getTime(): LogList uses
    // entry.id as its v-for key, and two notifications inside the same
    // millisecond — a metric and a lifecycle event fire together routinely —
    // would collide and cost a row.
    super(event.detail ?? "", event.containerId, event.ts, date, "stderr", event.detail ?? "");
  }

  getComponent(): Component {
    return CloudEventLogItem;
  }
}

export class SkippedLogsEntry extends LogEntry<string> {
  private _totalSkipped = ref(0);
  private lastSkipped: LogEntry<string | JSONObject>;

  constructor(
    date: Date,
    totalSkipped: number,
    public readonly firstSkipped: LogEntry<string | JSONObject>,
    lastSkipped: LogEntry<string | JSONObject>,
    private readonly loader: (i: SkippedLogsEntry) => Promise<void>,
  ) {
    super("", "", date.getTime(), date, "stderr", "info");
    this._totalSkipped.value = totalSkipped;
    this.lastSkipped = lastSkipped;
  }
  getComponent(): Component {
    return SkippedEntriesLogItem;
  }

  public get message(): string {
    return `Skipped ${this._totalSkipped.value} entries`;
  }

  public addSkippedEntries(totalSkipped: number, lastItem: LogEntry<string | JSONObject>) {
    this._totalSkipped.value += totalSkipped;
    this.lastSkipped = lastItem;
  }

  public get lastSkippedLog(): LogEntry<string | JSONObject> {
    return this.lastSkipped;
  }

  public async loadSkippedEntries(): Promise<void> {
    await this.loader(this);
  }

  public get totalSkipped(): number {
    return unref(this._totalSkipped);
  }
}

export class LoadMoreLogEntry extends LogEntry<string> {
  /**
   * Past the oldest container still here: `cloud` reads on from Dozzle Cloud, `offer` says it could.
   * `failed` and `stopped` wait for the reader to ask again.
   */
  public get past(): Past | undefined {
    return pastRef(this).value;
  }
  public set past(past: Past | undefined) {
    pastRef(this).value = past;
  }

  /** Set by the row on screen: resolves once lines can go in above the reader without cutting a swipe short. */
  declare public whenStill?: () => Promise<void>;

  /** Set by the row on screen, and called right before older lines go in above the reader. */
  declare public beforeInsert?: () => void;

  /** The id of the line every container's log is whole from. Above it, older lines still go in between. */
  declare public wholeFrom?: () => number | undefined;

  declare private loading?: Promise<boolean | "start">;

  constructor(
    date: Date,
    // Resolves true when the load brought lines, or "start" when it only reached a
    // container's start; either way another one may get further.
    private readonly loader: (i: LoadMoreLogEntry) => Promise<boolean | "start" | void>,
    public readonly rememberScrollPosition: boolean = true,
  ) {
    super("", "", date.getTime(), date, "stderr", "info");
  }

  getComponent(): Component {
    return LoadMoreLogItem;
  }

  /** One load at a time: the row can be drawn anew, as in another place, while one is on its way. */
  loadMore(): Promise<boolean | "start"> {
    return (this.loading ??= this.load().finally(() => (this.loading = undefined)));
  }
  private async load() {
    return (await this.loader(this)) || false;
  }
}

export type RangeEdgeAction = { label: string; run: () => void };

/**
 * Where a time range stops, at the top or the bottom of the stream, with the
 * ways to move that end. It takes the place of the load-more row once nothing is
 * left to load inside the range.
 */
export class RangeEdgeLogEntry extends LogEntry<string> {
  constructor(
    date: Date,
    public readonly edge: "start" | "end",
    public readonly actions: RangeEdgeAction[],
  ) {
    super("", "", date.getTime(), date, "stderr", "info");
  }

  getComponent(): Component {
    return RangeEdgeLogItem;
  }
}

type Past = "cloud" | "offer" | "failed" | "stopped";
const pasts = new WeakMap<LoadMoreLogEntry, ShallowRef<Past | undefined>>();
function pastRef(entry: LoadMoreLogEntry): ShallowRef<Past | undefined> {
  let existing = pasts.get(entry);
  if (!existing) pasts.set(entry, (existing = shallowRef<Past>()));
  return existing;
}

function patternMemoryRef(entry: LogEntry<any>): ShallowRef<PatternMemory | undefined> {
  let existing = patternMemories.get(entry);
  if (!existing) {
    existing = shallowRef<PatternMemory | undefined>(undefined);
    patternMemories.set(entry, existing);
  }
  return existing;
}

function matchedEventRef(entry: LogEntry<any>): ShallowRef<MatchedEvent | undefined> {
  let existing = matchedEvents.get(entry);
  if (!existing) {
    existing = shallowRef<MatchedEvent | undefined>(undefined);
    matchedEvents.set(entry, existing);
  }
  return existing;
}

export function asLogEntry(event: LogEvent): LogEntry<LogMessage> {
  const std = event.s === "unknown" ? "stderr" : (event.s ?? "stderr");
  // omitempty in Go, like every field but ts
  const containerId = event.c ?? "";
  const id = event.id ?? 0;
  const raw = event.rm ?? "";

  switch (event.t) {
    case "complex":
      return new ComplexLogEntry(event.m as JSONObject, containerId, id, new Date(event.ts), event.l, std, raw);
    case "group":
      return new GroupedLogEntry(
        (event.m as LogFragment[]).map((f) => f.m),
        containerId,
        id,
        new Date(event.ts),
        event.l,
        std,
        (event.m as LogFragment[]).map((f) => f.tp ?? 0),
      );
    case "single":
    default:
      return new SimpleLogEntry(
        event.m as string,
        containerId,
        id,
        new Date(event.ts),
        event.l,
        std,
        raw,
        event.tp ?? 0,
      );
  }
}
