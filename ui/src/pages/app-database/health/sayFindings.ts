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
const from = (f: Finding, unit: (n: number) => string) => (f.threshold ? ` ${f.level === "critical" ? "Critical" : "Warning"} limit: ${unit(f.threshold)}.` : "");
const percent = (n: number) => `${Math.round(n)}%`;

/** Since when the database counts what is used. */
const since = ({ server }: Health) => (server.stats_reset ? ` since ${sayDate(new Date(server.stats_reset))}` : "");

const SAY: Record<FindingKind, Say> = {
  idle_in_transaction: (f) => ({
    title: `A transaction has been open for ${spell(f.value)}`,
    text: `It is idle but still holds locks. Other sessions may have to wait, and old rows cannot be cleaned up.${from(f, spell)}`,
  }),
  connections: (f, { connections: { total, max } }) => ({
    title: `${sayCount(total)} of ${sayCount(max)} connections are in use`,
    text: `When all connections are in use, new connections are rejected and applications fail. End a stuck session to free a connection.${from(f, percent)}`,
  }),
  transaction_id_age: (f) => ({
    title: `The transaction ID age is ${formatCount(f.value)}`,
    text: `Near 2.1 billion the database stops saving data. Vacuum lowers the value. Long-running transactions prevent this.${from(f, formatCount)}`,
    to: "maintenance",
  }),
  invalid_index: (f) => ({
    title: `The index ${shortName(f.index)} is not valid`,
    text: `The index could not be created completely. It is not used for queries but still slows down changes to ${shortName(f.table)}. Remove it with a migration and create it again.`,
    to: "migrations",
  }),
  drift: (f) => ({
    title: `${plural(f.value, "difference")} from the migrations`,
    text: `The database structure was changed without a migration. The next release can fail.${from(f, (n) => plural(n, "difference"))}`,
    to: "migrations",
  }),
  dead_tuples: (f) => ({
    title: `${percent(f.value)} of the rows of ${shortName(f.table)} are dead rows`,
    text: `Dead rows are changed or deleted rows that still use disk space. The database has not removed them for several minutes, so the table grows and becomes slower.${from(f, percent)}`,
    to: "maintenance",
  }),
  long_running: (f) => ({ title: `A query has been running for ${spell(f.value)}`, text: "It holds its locks until it finishes." }),
  blocking: (f) => ({
    title: `Process ${f.pid} has been blocked for ${spell(f.value)}`,
    text: `${holdersOf(f.blocked_by ?? [])} a lock that it needs.`,
  }),
  unused_index: (f, health) => ({
    title: `The index ${shortName(f.index)} is not used`,
    text: `It uses ${formatBytes(f.size_bytes ?? 0)} and slows down changes to ${shortName(f.table)}. It has not been read${since(health)}.`,
    to: "migrations",
  }),
  duplicate_index: (f) => ({
    title: `${shortName(f.table)} has two identical indexes`,
    text: `${listed((f.indexes ?? []).map(shortName))} contain the same columns. Remove one of them.`,
    to: "migrations",
  }),
};

export const sayFinding = (finding: Finding, health: Health): Said => SAY[finding.kind]?.(finding, health) ?? { title: "Unknown finding", text: "" };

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
  server: "Database size and age", extensions: "Extensions", connections: "Connections", tables: "Tables", indexes: "Indexes",
  sessions: "Sessions", blocking: "Locks", replication: "Replication", statements: "Queries", drift: "Database structure",
};
/** A part that could not be read. */
export const sectionName = (section: string): string => SECTIONS[section] ?? "Part of the database";

const FINE: [text: string, section: string, kinds: FindingKind[]][] = [
  ["All indexes are valid, with no duplicates", "indexes", ["invalid_index", "duplicate_index"]],
  ["All indexes are in use", "indexes", ["unused_index"]],
  ["No blocked sessions", "blocking", ["blocking"]],
  ["No stuck or long-running sessions", "sessions", ["idle_in_transaction", "long_running"]],
  ["The database removes dead rows in time", "tables", ["dead_tuples"]],
  ["Enough free connections", "connections", ["connections"]],
  ["Transaction ID age is low", "server", ["transaction_id_age"]],
  ["The structure matches the migrations", "drift", ["drift"]],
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
  if (limits.critical && limits.warning && value >= limits.warning) return `Critical at ${unit(limits.critical)}`;
  if (limits.warning) return `Warning at ${unit(limits.warning)}`;
  return limits.critical ? `Critical at ${unit(limits.critical)}` : "";
}
