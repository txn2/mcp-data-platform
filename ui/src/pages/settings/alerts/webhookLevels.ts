import { levelOf, sayLevel, thresholdsOf, type Level, type LevelSpec, type Thresholds } from "../section/levelWords";
import { MINUTE, sayTime } from "../section/say";

// What can go wrong with incoming webhooks, and from when people hear of it
// (#3515). Some of it is judged for each source, some for each server.

export const SOURCE_LEVELS = [
  { id: "unauthorized_percent", label: "Refused as not signed in", short: "refused requests", help: "The share of requests with a wrong or missing signature, in 15 minutes, from 20 requests on. An attack, or a secret that changed.", unit: "%", max: 100, decimals: true },
  { id: "ack_p99_ms", label: "Slow answers", short: "slow answers", help: "The slowest 1 in 100 answers in 5 minutes. A sender may give up and send again.", unit: "ms", max: 600_000 },
  { id: "compaction_overdue_minutes", label: "Files packed late", short: "files packed late", help: "Events are packed into files at regular times. This is how late the oldest file is. The events are safe and can be queried, but queries are slower. If packing fails, people get a warning even without a level.", unit: "minutes", max: 10_080 },
] as const satisfies readonly LevelSpec[];
export type SourceLevel = (typeof SOURCE_LEVELS)[number]["id"];

export const SERVER_LEVELS = [
  { id: "spool_fill_percent", label: "Buffer that is used", short: "buffer that is used", help: "Of the room that the server may use for waiting events.", unit: "%", max: 100 },
  { id: "spool_age_percent", label: "Longest wait", short: "longest wait", help: "How long the oldest event has waited, as a share of the longest time allowed.", unit: "%", max: 100 },
  { id: "drain_failures", label: "Failed attempts in a row", short: "failed attempts in a row", help: "Moving the events to the file storage failed this many times, one after the other.", unit: "attempts", max: 10_000 },
  { id: "spool_volume_free_percent", label: "Free room on the disk", short: "free room on the disk", help: "Of the whole disk that the buffer is on.", unit: "%", max: 100, low: true },
] as const satisfies readonly LevelSpec[];
export type ServerLevel = (typeof SERVER_LEVELS)[number]["id"];

export const levelsOf = <K extends string, V>(specs: readonly { id: K }[], of: (id: K) => V) => Object.fromEntries(specs.map((l) => [l.id, of(l.id)])) as Record<K, V>;

/** What the server keeps for one source, or for all of them. */
export type SourceRules = Partial<Record<SourceLevel, Thresholds>> & { refusal_minutes?: number; silent_after_minutes?: number };

/** A source that is judged differently from the others. A level it does not have is the one of all sources. */
export interface OwnLevels {
  source: string;
  /** In seconds. Null: nobody is told that it went quiet. */
  quiet: number | null;
  own: Partial<Record<SourceLevel, Level>>;
  /** What the page has no field for, kept as it is. */
  kept?: Pick<SourceRules, "refusal_minutes">;
}

export function readOwn(source: string, r: SourceRules): OwnLevels {
  const own = Object.fromEntries(SOURCE_LEVELS.filter((l) => r[l.id]).map((l) => [l.id, levelOf(r[l.id])]));
  return { source, quiet: r.silent_after_minutes ? r.silent_after_minutes * MINUTE : null, own, ...(r.refusal_minutes === undefined ? {} : { kept: { refusal_minutes: r.refusal_minutes } }) };
}

export function writeOwn({ quiet, own, kept }: OwnLevels): SourceRules {
  const levels = Object.fromEntries(SOURCE_LEVELS.flatMap((l) => (own[l.id] ? [[l.id, thresholdsOf(own[l.id]!)]] : [])));
  return { ...kept, ...levels, ...(quiet === null ? {} : { silent_after_minutes: quiet / MINUTE }) };
}

/** "Told after 2 hours without an event. Refused as not signed in: warn at 20%, critical at 40%" */
export function sayOwn({ quiet, own }: OwnLevels): string {
  const said = SOURCE_LEVELS.flatMap((l) => (own[l.id] ? [`${l.label}: ${sayLevel(own[l.id]!, l.unit)}`] : []));
  return [...(quiet === null ? [] : [`Told after ${sayTime(quiet)} without an event`]), ...said].join(". ");
}
