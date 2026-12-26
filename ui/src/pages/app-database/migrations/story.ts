import type { Compared, Lock, Migration, MigrationEvent, MigrationReport, RecordProblem, SchemaRow, Tried, TriedObject } from "@/api/appdb/migrations";
import { plural, sayCount } from "@/lib/values";
import { listed } from "../words";

// What the part "Migrations" says about a schema (#3468).

export const isWaiting = ({ state }: Migration): boolean => state === "pending";
export const waitingOf = (report: MigrationReport): Migration[] => (report.migrations ?? []).filter(isWaiting);
/** The newest first. */
export const appliedOf = (report: MigrationReport): Migration[] => (report.migrations ?? []).filter((m) => !isWaiting(m)).reverse();

/** Where in the list of schemas one belongs: "54 migrations, app, prod". */
export function sayWhere({ migrations, application }: SchemaRow): string {
  if (migrations === 0) return "No migrations";
  if (!application) return `${plural(migrations, "migration")}, not assigned to an application`;
  return [plural(migrations, "migration"), application.name, listed(application.environments ?? [])].filter(Boolean).join(", ");
}

/** A schema that nobody can release into yet. */
export const needsDecision = (s: SchemaRow): boolean => s.exists && (s.migrations === 0 || !s.application);

/** The last failure of a migration that still waits, if nothing was done to it since. */
export function failureOf(report: MigrationReport): { migration: Migration; event: MigrationEvent } | undefined {
  const [first] = waitingOf(report);
  const last = (report.events ?? []).find((e) => first && e.version === first.version);
  return first && last?.event === "failed" ? { migration: first, event: last } : undefined;
}

/** Why the database refused it, where the reason is one that people can act on. */
export function whyFailed(detail = ""): string {
  if (/lock_not_available|55P03/.test(detail)) return "The table was in use for more than 10 seconds. Try again when fewer people use the application.";
  if (/query_canceled|57014/.test(detail)) return "The migration exceeded the query timeout of this connection.";
  return detail ? `Database error: ${detail.replace(/^[a-z_ ]+: /, "").replace(/\.$/, "")}.` : "";
}

const AGREE = "No migrations are applied until this is resolved.";

export const RECORD: Record<RecordProblem["kind"], { title: (n: number) => string; text: (name: string, n: number, last: number) => string; fix: string; restore: boolean }> = {
  changed: {
    title: (n) => `Migration ${n} is different from the applied version`,
    text: (name) => `The version of “${name}” that was applied to the database is different from the version in the portal. ${AGREE} This can happen when one of the two databases was restored from a backup, or when the table of applied migrations was edited manually.`,
    fix: "After a manual edit: restore the original row in the table of applied migrations.",
    restore: true,
  },
  unknown: {
    title: (n) => `Migration ${n} is missing in the portal`,
    text: () => `The migration was applied to the database, but the portal does not have it. ${AGREE} This can happen when the database of the portal was restored from an older backup.`,
    fix: "After a manual edit: delete the row that was added to the table of applied migrations.",
    restore: true,
  },
  skipped: {
    title: (n) => `Migration ${n} is missing in the database`,
    text: (_name, n, last) => `Migration ${last} is applied, but the earlier migration ${n} is not recorded in the database. ${AGREE} This can happen when the table of applied migrations was edited manually.`,
    fix: "Add the missing row to the table of applied migrations. The history shows when the migration was applied.",
    restore: false,
  },
};

const KINDS: Record<string, string> = {
  table: "Table", column: "Column", constraint: "Constraint", index: "Index", trigger: "Trigger", policy: "Row security policy", partition: "Partition", row_security: "Row-level security",
  view: "View", materialized_view: "Materialized view", function: "Function", procedure: "Procedure", aggregate: "Aggregate function", enum: "Enum", domain: "Data type", type: "Data type",
  sequence: "Sequence", extension: "Extension", rule: "Rewrite rule",
};
export function kindWord(kind: string): string {
  const word = KINDS[kind] ?? kind.replace(/_/g, " ");
  return word.charAt(0).toUpperCase() + word.slice(1);
}

const CHANGED = { new: "New", changed: "Changed:", removed: "Removed:" };
function sayObject({ kind, name, change }: TriedObject): string {
  const word = kindWord(kind).toLowerCase();
  if (kind === "table") return change === "new" ? "New table" : `${change === "removed" ? "Removed" : "Changed"} table`;
  return `${CHANGED[change]} ${word} ${name}`;
}

/** The strongest first: what others can still do with a table while it is held. */
const LOCKS: [mode: string, says: string, known: string][] = [
  ["AccessExclusiveLock", "the table cannot be read or changed", "ACCESS EXCLUSIVE"],
  ["ExclusiveLock", "the table can be read but not changed", "EXCLUSIVE"],
  ["ShareRowExclusiveLock", "the table can be read but not changed", "SHARE ROW EXCLUSIVE"],
  ["ShareLock", "the table can be read but not changed", "SHARE"],
  ["ShareUpdateExclusiveLock", "the table can be read and changed", "SHARE UPDATE EXCLUSIVE"],
  ["RowExclusiveLock", "the table can be read and changed", "ROW EXCLUSIVE"],
  ["RowShareLock", "the table can be read and changed", "ROW SHARE"],
  ["AccessShareLock", "the table can be read and changed", "ACCESS SHARE"],
];

export interface TriedTable {
  name: string;
  kind: string;
  changes: string[];
  /** What others can do meanwhile, and what PostgreSQL calls it. */
  lock?: { says: string; known: string };
}

/** What a try did, by the table it did it to. Each table says what others can do with it meanwhile. */
export function triedTables({ objects, locks }: Tried): TriedTable[] {
  const by = new Map<string, TriedObject[]>();
  for (const o of objects ?? []) {
    const name = [o.schema, o.table || o.name].filter(Boolean).join(".");
    by.set(name, [...(by.get(name) ?? []), o]);
  }
  const held = (name: string) => LOCKS.find(([mode]) => (locks ?? []).some((l: Lock) => l.relation === name && l.mode === mode));
  // A table that others point to is locked too, though nothing in it changes.
  const others = (locks ?? []).map((l) => l.relation).filter((name, i, all) => !by.has(name) && all.indexOf(name) === i && (LOCKS.findIndex(([m]) => m === held(name)?.[0]) < 4) && !(objects ?? []).some((o) => `${o.schema}.${o.name}` === name));
  return [...by.keys(), ...others].map((name) => {
    const its = by.get(name) ?? [];
    const fresh = its.some((o) => o.kind === "table" && o.change === "new");
    const lock = held(name);
    return {
      name, kind: its.some((o) => o.table) || its.length === 0 ? "Table" : kindWord(its[0]!.kind),
      changes: fresh ? ["New table"] : its.length ? its.map(sayObject) : ["No data changes"],
      lock: fresh ? { says: "new table, not in use yet", known: "" } : lock && { says: lock[1], known: lock[2] },
    };
  });
}

/** "Migrations 9 and 10 work", or up to where they do. */
export function sayWorked(versions: number[]): string {
  if (versions.length === 0) return "The migrations could not be tested";
  return versions.length === 1 ? `Test of migration ${versions[0]} was successful` : `Tests of migrations ${versions[0]} ${versions.length === 2 ? "and" : "to"} ${versions[versions.length - 1]} were successful`;
}

const DID: Record<string, string> = { added: "added", edited: "changed", applied: "applied", reverted: "rolled back", failed: "could not apply", adopted: "imported the schema as" };
export const sayEvent = (event: string): string => DID[event] ?? event;

export const DIFFERENT = [
  { change: "added", title: "Only in the database", text: "Not created by a migration." },
  { change: "missing", title: "Only in the migrations", text: "No longer in the database." },
  { change: "changed", title: "Different", text: "Crossed out: in the migrations. Underlined: in the database." },
] as const;

/** The differences as text, for a message to somebody who makes a migration of them. */
export const asText = ({ schema, differences }: Compared): string =>
  [`Differences between the schema ${schema} and its migrations:`, ...DIFFERENT.flatMap(({ change, title }) => {
    const its = (differences ?? []).filter((d) => d.change === change);
    return its.length === 0 ? [] : [`${title}:`, ...its.map((d) => `- ${kindWord(d.kind)} ${d.object}${d.expected ? `, in the migrations: ${d.expected}` : ""}${d.live ? `, in the database: ${d.live}` : ""}`)];
  })].join("\n");

const RECORD_FIRST = { title: "The applied migrations do not match the portal", text: "You can compare again after this is resolved." };
/** Why a schema was not compared, and what would make it possible. */
export const WHY_NOT: Record<string, { title: string; text: string; settings?: boolean; again?: boolean }> = {
  may_not_create_databases: {
    title: "The user of this connection cannot create databases",
    text: "The comparison requires a temporary test database. Give the user the CREATEDB permission, or set another database server for tests in the settings.",
    settings: true,
  },
  record_differs: RECORD_FIRST,
  not_applied: { title: "No migrations have been applied yet", text: "The comparison is available after the first migration." },
  no_answer: { title: "The database did not respond", text: "Try again in a moment.", again: true },
};

export const isAre = (n: number, is: string, are: string): string => (n === 1 ? is : are);
export const sayMigrations = (n: number): string => (n === 1 ? "1 migration" : `${sayCount(n)} migrations`);

/** The record names a release's person and application in one text: "ana@example.com (application shop)". */
export function whoActed(who = ""): { person: string; application?: string } {
  const [, person, application] = /^(\S+) \(application (.+)\)$/.exec(who) ?? [];
  return person ? { person, application } : { person: who };
}
