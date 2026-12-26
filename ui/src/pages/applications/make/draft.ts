import type { DatabaseChoice, NewApplication } from "@/api/applications/list";
import { filled, newRow, textOf, type Row, type RowColumn } from "@/lib/rows";

// What a new application starts with.

export const ENVIRONMENTS_MOST = 10;
export const NAME_MOST = 63;
const NAME = /^[a-z](?:-?[a-z0-9])*$/;

/** What people type for a name, as a name can be: "Order System" is "order-system". */
export const asName = (text: string) => text.trim().toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
export const checkName = (name: string) => (NAME.test(name) ? "" : "Start with a letter. Use small letters, numbers and single dashes.");

const SCHEMA = /^[a-z_][a-z0-9_]*$/;
export const asSchema = (text: string) => text.trim().toLowerCase().replace(/[^a-z0-9_]+/g, "_").replace(/^_+|_+$/g, "");
export const checkSchema = (name: string) => (SCHEMA.test(name) ? "" : "Start with a letter. Use small letters, numbers and _ only.");

export const ENVIRONMENT: RowColumn[] = [{ id: "name", label: "Name", required: true, max: 32, placeholder: "test", fix: asName, check: checkName }];

export interface Draft {
  name: string;
  description: string;
  environments: Row[];
  tables: "no" | "yes";
  connection: string | null;
  schemaFrom: "new" | "old";
  /** The name of the new schema, empty for the application's. */
  schemaName: string;
  schema: string | null;
}

export const newDraft = (): Draft => ({ name: "", description: "", environments: [newRow(ENVIRONMENT, ["dev"]), newRow(ENVIRONMENT, ["prod"])], tables: "no", connection: null, schemaFrom: "new", schemaName: "", schema: null });

export const namesIn = (rows: Row[]) => filled(ENVIRONMENT, rows).map((r) => textOf(r, "name"));

/** The schema a new application gets when no name is typed for it. */
export const schemaOf = ({ schemaName, name }: Pick<Draft, "schemaName" | "name">) => schemaName || asSchema(name);

/** Why the schema cannot be used, or "". */
export function schemaProblem(name: string, database: DatabaseChoice | undefined): string {
  const there = (database?.schemas ?? []).find((s) => s.name === name);
  if (!there) return "";
  return there.held_by ? `The application ${there.held_by} uses the schema ${name}. Enter another name.` : `A schema called ${name} already exists. Enter another name, or select the existing one.`;
}

export const inputOf = (d: Draft): NewApplication => ({
  name: d.name,
  description: d.description.trim(),
  environments: namesIn(d.environments),
  ...(d.tables === "yes" ? { connection: d.connection ?? "", schema: d.schemaFrom === "new" ? schemaOf(d) : (d.schema ?? "") } : {}),
});

/** "A release goes to dev first, then to prod, which people use." */
export function sayOrder(names: string[]): string {
  if (names.length === 0) return "";
  if (names.length === 1) return `Each release goes to ${names[0]} at once, and people use it there.`;
  const [first, ...rest] = names;
  const between = rest.slice(0, -1);
  return `A release goes to ${first} first. You then promote it to ${[...between, rest[rest.length - 1]].join(", then to ")}, which people and other systems use.`;
}
