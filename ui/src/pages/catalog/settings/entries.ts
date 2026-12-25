import type { CatalogPart, ConnectionName, Exclusion, ScanSettings } from "@/api/admin/hooks/catalogScans";

// What is left out of the catalog, as names whose parts are separated by dots.

/** A name with a dot in it is quoted, so a dot between quotes separates nothing. */
const partsOf = (entry: string) => entry.match(/"(?:[^"]|"")*"|[^."]+/g) ?? [];

/** What a name stands for on a connection of this kind. */
export function entryWord(kind: string, entry: string): string {
  const parts = partsOf(entry);
  if (kind === "trino") return ["Catalog", "Schema", "Table"][Math.min(parts.length, 3) - 1] ?? "Catalog";
  if (kind === "api") return "Operation";
  const root = parts[0];
  if (parts.length === 1) return root === "mutation" ? "All mutations" : root === "query" ? "All queries" : "Part";
  return root === "mutation" ? "Mutation" : "Query";
}

const LEVELS: Record<string, string> = {
  catalog: "Catalog", schema: "Schema", table: "Table or view", operation: "Operation", description: "Whole description",
  queries: "All queries", mutations: "All mutations", query: "Query", mutation: "Mutation", group: "Group",
};
const ONE = new Set(["table", "operation", "query", "mutation"]);

export const levelWord = (level: string) => LEVELS[level] ?? "Part";
/** Whether it holds others, so that their number says something. */
export const holdsMany = ({ level }: CatalogPart) => !ONE.has(level);

/** Whether leaving out `by` leaves out `entry` too. An operation is left out by its whole name, dots included. */
export const isUnder = (kind: string, entry: string, by: string) => entry === by || (kind !== "api" && entry.startsWith(`${by}.`));

/** Without those that another one holds. */
export const tidied = (kind: string, entries: string[]) => [...new Set(entries)].filter((e) => !entries.some((by) => by !== e && isUnder(kind, e, by)));

/** A name as somebody typed it, or null when it cannot be one. */
export function readEntry(text: string): string | null {
  const entry = text.trim().replace(/^\.+|\.+$/g, "");
  return entry && !/[\s,]/.test(entry) ? entry : null;
}

const isOf = (a: ConnectionName, b: ConnectionName) => a.connection_kind === b.connection_kind && a.connection === b.connection;

export const entriesOf = ({ exclusions }: Pick<ScanSettings, "exclusions">, of: ConnectionName) => exclusions.filter((x) => isOf(x, of)).flatMap((x) => x.entries);

/** The settings with other entries for one connection. None at all takes the connection out of them. */
export function withEntries(exclusions: Exclusion[], of: ConnectionName, entries: string[]): Exclusion[] {
  const at = exclusions.findIndex((x) => isOf(x, of));
  const rest = exclusions.filter((x) => !isOf(x, of));
  if (entries.length === 0) return rest;
  rest.splice(at < 0 ? rest.length : at, 0, { connection_kind: of.connection_kind, connection: of.connection, entries });
  return rest;
}

export const isDeleted = ({ deleted_connections: gone }: ScanSettings, of: ConnectionName) => gone.some((g) => isOf(g, of));
