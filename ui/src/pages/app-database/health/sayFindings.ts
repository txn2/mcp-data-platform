import type { Finding, FindingKind, Health, Session } from "@/api/appdb/health";
import type { AppDBThresholds } from "@/api/admin/hooks";
import { formatCount } from "@/lib/chart";
import { formatBytes } from "@/lib/format";
import { plural, sayCount, sayDate } from "@/lib/values";
import { listed, shortName, spell } from "../words";

// What Health says about each thing it found (#3467), in the words of the page.

export interface Said {
  title: string;
  /** What it means. */
  text: string;
  /** Where the fix is made. */
  to?: "maintenance" | "migrations";
}

function holdersOf(pids: number[]): string {
  if (pids.length === 0) return "Another process holds";
  return pids.length === 1 ? `Process ${pids[0]} holds` : `Processes ${listed(pids.map(String))} hold`;
}

type Say = (f: Finding, health: Health) => Said;

/** "Warning from 5 minutes on." */
const from = (f: Finding, unit: (n: number) => string) => (f.threshold ? ` ${f.level === "critical" ? "Critical" : "Warning"} from ${unit(f.threshold)} on.` : "");
const percent = (n: number) => `${Math.round(n)}%`;

/** Since when the database counts what is used. */
const since = ({ server }: Health) => (server.stats_reset ? ` since the counting started on ${sayDate(new Date(server.stats_reset))}` : "");

const SAY: Record<FindingKind, Say> = {
  idle_in_transaction: (f) => ({
    title: `A session has kept a transaction open for ${spell(f.value)}`,
    text: `It does nothing, but it still holds its locks. Others may have to wait for them, and old rows cannot be cleaned up.${from(f, spell)}`,
  }),
  connections: (f, { connections: { total, max } }) => ({
    title: `${sayCount(total)} of ${sayCount(max)} connections are in use`,
    text: `When all are in use, the database refuses new ones, and the applications that use it fail. Ending a session that is stuck frees one.${from(f, percent)}`,
  }),
  transaction_id_age: (f) => ({
    title: `The transaction ID age is ${formatCount(f.value)}`,
    text: `Near 2.1 billion the database refuses to save anything. Cleaning up (vacuum) lowers it. A transaction that stays open for long keeps it from doing so.${from(f, formatCount)}`,
    to: "maintenance",
  }),
  invalid_index: (f) => ({
    title: `The index ${shortName(f.index)} cannot be used`,
    text: `Building this index failed, so the database never reads it, but still updates it at every change of ${shortName(f.table)}. Remove it with a migration and create it again.`,
    to: "migrations",
  }),
  drift: (f) => ({
    title: `${plural(f.value, "thing differs", "things differ")} from the migrations`,
    text: `Someone or something changed the structure of the database without a migration. The next release can fail because of it.${from(f, (n) => plural(n, "difference"))}`,
    to: "migrations",
  }),
  dead_tuples: (f) => ({
    title: `${percent(f.value)} of the rows of ${shortName(f.table)} are dead`,
    text: `They were changed or deleted and still take room. They come up faster than the database cleans them up, so the table grows and gets slower.${from(f, percent)}`,
    to: "maintenance",
  }),
  long_running: (f) => ({ title: `A query has been running for ${spell(f.value)}`, text: "It holds its locks until it ends." }),
  blocking: (f) => ({
    title: `Process ${f.pid} has been waiting for ${spell(f.value)}`,
    text: `${holdersOf(f.blocked_by ?? [])} a lock that it needs.`,
  }),
  unused_index: (f, health) => ({
    title: `The index ${shortName(f.index)} has not been used`,
    text: `It takes ${formatBytes(f.size_bytes ?? 0)} and is updated at every change of ${shortName(f.table)}. Nothing has read it${since(health)}.`,
    to: "migrations",
  }),
  duplicate_index: (f) => ({
    title: `Two indexes on ${shortName(f.table)} are the same`,
    text: `${listed((f.indexes ?? []).map(shortName))} hold the same columns. One is enough.`,
    to: "migrations",
  }),
};

export const sayFinding = (finding: Finding, health: Health): Said => SAY[finding.kind]?.(finding, health) ?? { title: "Something was found that this page has no words for", text: "" };

export const findingId = ({ kind, pid, table, index }: Finding): string => [kind, pid, table, index].filter(Boolean).join(":");

const ORDER = { critical: 0, warning: 1, info: 2 };

/** What needs attention, the worst first, and what is only worth a look. */
export function sortFindings(health: Health): { attention: Finding[]; look: Finding[] } {
  const all = [...(health.findings ?? [])].sort((a, b) => ORDER[a.level] - ORDER[b.level]);
  return { attention: all.filter((f) => f.level !== "info"), look: all.filter((f) => f.level === "info") };
}

/** The sessions that a finding is about: its own, and the ones that make it wait. */
export function sessionsOf(finding: Finding, health: Health): { own?: Session; holders: Session[] } {
  if (finding.kind === "blocking") return { holders: health.blocking?.find((b) => b.pid === finding.pid)?.holders ?? [] };
  return { own: health.sessions?.find((s) => s.pid === finding.pid), holders: [] };
}

const SECTIONS: Record<string, string> = {
  server: "The size and the age of the database", extensions: "The extensions", connections: "The connections", tables: "The tables", indexes: "The indexes",
  sessions: "The sessions", blocking: "Who waits for a lock", replication: "The copies of the database", statements: "The queries", drift: "The structure",
};
/** A part that could not be read. */
export const sectionName = (section: string): string => SECTIONS[section] ?? "A part of the database";

const FINE: [text: string, section: string, kinds: FindingKind[]][] = [
  ["All indexes can be used, and none is there twice", "indexes", ["invalid_index", "duplicate_index"]],
  ["All indexes are used", "indexes", ["unused_index"]],
  ["Nobody waits for a lock", "blocking", ["blocking"]],
  ["No session is stuck or runs long", "sessions", ["idle_in_transaction", "long_running"]],
  ["No table has too many dead rows", "tables", ["dead_tuples"]],
  ["Enough connections are free", "connections", ["connections"]],
  ["The transaction ID age is low", "server", ["transaction_id_age"]],
  ["The structure is as in the migrations", "drift", ["drift"]],
];

/** What was read and is fine. A part that was not read is not in it. */
export function fineOf(health: Health): string[] {
  const failed = new Set((health.errors ?? []).map((e) => e.section));
  const found = new Set((health.findings ?? []).map((f) => f.kind));
  const compared = !!health.drift?.checked_at && health.drift.differences === 0 && !health.drift.unchecked?.length;
  return FINE.filter(([, section, kinds]) => !failed.has(section) && !kinds.some((k) => found.has(k)) && (section !== "drift" || compared)).map(([text]) => text);
}

/** From where on a number is worth a warning: "Warning from 80% on", or "Critical from 95% on" once it is past that. */
export function sayLimit(value: number, limits: AppDBThresholds | undefined, unit: (n: number) => string): string {
  if (!limits) return "";
  if (limits.critical && limits.warning && value >= limits.warning) return `Critical from ${unit(limits.critical)} on`;
  if (limits.warning) return `Warning from ${unit(limits.warning)} on`;
  return limits.critical ? `Critical from ${unit(limits.critical)} on` : "";
}
