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
  if (!application) return `${plural(migrations, "migration")}, in no application`;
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
  if (/lock_not_available|55P03/.test(detail)) return "The table it changes was in use for more than 10 seconds. Choose a time when few people use the application.";
  if (/query_canceled|57014/.test(detail)) return "It took longer than the longest time that a query may take on this connection.";
  return detail ? `The database gave this reason: ${detail.replace(/^[a-z_ ]+: /, "").replace(/\.$/, "")}.` : "";
}

const AGREE = "Until both agree, no migration is applied.";

export const RECORD: Record<RecordProblem["kind"], { title: (n: number) => string; text: (name: string, n: number, last: number) => string; fix: string; restore: boolean }> = {
  changed: {
    title: (n) => `Migration ${n} is not the one that was applied`,
    text: (name) => `The database has a different version of “${name}” on record than the portal. ${AGREE} It can happen when one of the two databases was restored from a backup, or when the record in the database was changed by hand.`,
    fix: "After a change by hand: put the changed row of the record back as it was.",
    restore: true,
  },
  unknown: {
    title: (n) => `The portal does not have migration ${n}`,
    text: () => `The database has it on record as applied, but it is not among the migrations that the portal keeps. ${AGREE} It can happen when the database of the portal was restored from an older backup.`,
    fix: "After a change by hand: remove the row that was added to the record.",
    restore: true,
  },
  skipped: {
    title: (n) => `Migration ${n} is missing in the database`,
    text: (_name, n, last) => `A later one, ${last}, is applied, but ${n} is not on record there. ${AGREE} It can happen when the record in the database was changed by hand.`,
    fix: "Add the missing row to the record again. The history says when the migration was applied.",
    restore: false,
  },
};

const KINDS: Record<string, string> = {
  table: "Table", column: "Column", constraint: "Rule", index: "Index", trigger: "Trigger", policy: "Access rule", partition: "Part of a table", row_security: "Row protection",
  view: "View", materialized_view: "Stored view", function: "Function", procedure: "Procedure", aggregate: "Aggregate function", enum: "List of values", domain: "Data type", type: "Data type",
  sequence: "Number series", extension: "Extension", rule: "Rewrite rule",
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
  ["AccessExclusiveLock", "nobody can read or change it", "ACCESS EXCLUSIVE"],
  ["ExclusiveLock", "it can be read, but not changed", "EXCLUSIVE"],
  ["ShareRowExclusiveLock", "it can be read, but not changed", "SHARE ROW EXCLUSIVE"],
  ["ShareLock", "it can be read, but not changed", "SHARE"],
  ["ShareUpdateExclusiveLock", "reading and changing go on", "SHARE UPDATE EXCLUSIVE"],
  ["RowExclusiveLock", "reading and changing go on", "ROW EXCLUSIVE"],
  ["RowShareLock", "reading and changing go on", "ROW SHARE"],
  ["AccessShareLock", "reading and changing go on", "ACCESS SHARE"],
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
      changes: fresh ? ["New table"] : its.length ? its.map(sayObject) : ["Nothing in it changes"],
      lock: fresh ? { says: "it is new, so nobody uses it yet", known: "" } : lock && { says: lock[1], known: lock[2] },
    };
  });
}

/** "Migrations 9 and 10 work", or up to where they do. */
export function sayWorked(versions: number[]): string {
  if (versions.length === 0) return "None of them could be tried";
  return versions.length === 1 ? `Migration ${versions[0]} works` : `Migrations ${versions[0]} ${versions.length === 2 ? "and" : "to"} ${versions[versions.length - 1]} work`;
}

const DID: Record<string, string> = { added: "added", edited: "changed", applied: "applied", reverted: "took back", failed: "could not apply", adopted: "took over the schema as" };
export const sayEvent = (event: string): string => DID[event] ?? event;

export const DIFFERENT = [
  { change: "added", title: "Only in the database", text: "No migration makes them. Someone or something else did." },
  { change: "missing", title: "Only in the migrations", text: "They are gone from the database." },
  { change: "changed", title: "Not the same", text: "Crossed out: as in the migrations. Underlined: as in the database now." },
] as const;

/** The differences as text, for a message to somebody who makes a migration of them. */
export const asText = ({ schema, differences }: Compared): string =>
  [`Differences between the schema ${schema} and its migrations:`, ...DIFFERENT.flatMap(({ change, title }) => {
    const its = (differences ?? []).filter((d) => d.change === change);
    return its.length === 0 ? [] : [`${title}:`, ...its.map((d) => `- ${kindWord(d.kind)} ${d.object}${d.expected ? `, in the migrations: ${d.expected}` : ""}${d.live ? `, in the database: ${d.live}` : ""}`)];
  })].join("\n");

const RECORD_FIRST = { title: "The record of the migrations does not agree with the portal", text: "It can be compared again when this is solved." };
/** Why a schema was not compared, and what would make it possible. */
export const WHY_NOT: Record<string, { title: string; text: string; settings?: boolean; again?: boolean }> = {
  may_not_create_databases: {
    title: "The user of this connection may not create databases",
    text: "To compare, the portal builds the structure from the migrations in a database that it deletes afterwards. For that its user needs the right CREATEDB, or the settings name another database server for tests.",
    settings: true,
  },
  record_differs: RECORD_FIRST,
  not_applied: { title: "No migration is applied yet", text: "It can be compared when the first one is applied." },
  no_answer: { title: "The database did not answer", text: "Try again in a moment.", again: true },
};

export const isAre = (n: number, is: string, are: string): string => (n === 1 ? is : are);
export const sayMigrations = (n: number): string => (n === 1 ? "1 migration" : `${sayCount(n)} migrations`);

/** The record names a release's person and application in one text: "ana@example.com (application shop)". */
export function whoActed(who = ""): { person: string; application?: string } {
  const [, person, application] = /^(\S+) \(application (.+)\)$/.exec(who) ?? [];
  return person ? { person, application } : { person: who };
}
