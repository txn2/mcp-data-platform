import type { ChangedOperation, SchemaDifference, SchemaProblem, SchemaState } from "@/api/admin/hooks/connectionSchema";
import { listed } from "@/lib/peopleWords";
import { plural, sayCount } from "@/lib/values";

// The schema of a GraphQL API in words (#3465).

export const holdsOne = (s: SchemaState): boolean => Boolean(s.schema_hash) || s.operation_count > 0;

const TRY = "Try again later, or upload the schema.";

/** Why it could not be read, and what to do. */
const PROBLEMS: Record<SchemaProblem, { why: string; todo: string }> = {
  not_given: { why: "The API does not publish its schema.", todo: "Upload the schema instead. You can get the file from the provider of the API." },
  no_answer: { why: "The API did not respond in time.", todo: "Try again later." },
  firewall: { why: "A firewall in front of the API blocked the request.", todo: "The firewall may block the User-Agent of the portal. Ask the provider of the API to allow it, set another User-Agent in the settings, or upload the schema." },
  too_large: { why: "The schema is larger than the maximum response size.", todo: "Increase the maximum response size in the settings, or upload the schema." },
  sign_in: { why: "The API rejected the sign-in.", todo: "Check the sign-in of this connection, then refresh the schema." },
  no_catalog: { why: "The API catalog has no GraphQL schema.", todo: "Add the schema to the catalog." },
  other: { why: "The API returned a response that is not a schema.", todo: TRY },
};

/** An uploaded schema stays right when the API does not give out its own. */
export const isCalm = (s: SchemaState): boolean => holdsOne(s) && s.source === "upload" && s.error_kind === "not_given";

export function sayProblem(s: SchemaState): string {
  const { why, todo } = PROBLEMS[s.error_kind ?? "other"];
  if (isCalm(s)) return `${why} The uploaded schema is still in use. When the API changes, upload a new schema.`;
  return [why, todo, holdsOne(s) && "The current schema is still in use."].filter(Boolean).join(" ");
}

export const LISTS = [
  { id: "removed", title: "Removed", help: "Calls to these operations fail." },
  { id: "changed", title: "Changed", help: "" },
  { id: "added", title: "New", help: "" },
] as const;

/** "1 removed, 2 changed, 3 new", or "" when all is the same. */
export const sayChanges = ({ totals: { removed, changed, added } }: SchemaDifference): string =>
  [[removed, "removed"], [changed, "changed"], [added, "new"]].filter(([n]) => n).map(([n, word]) => `${sayCount(n as number)} ${word}`).join(", ");

const KINDS = { script: "automation", endpoint: "endpoint", prompt: "prompt" };

/** The removed and changed ones that something uses here. */
const inUse = ({ removed, changed }: SchemaDifference): ChangedOperation[] => [...(removed ?? []), ...(changed ?? [])].filter((o) => o.used_by?.length);

/** Who has to be looked at after a change, or null when nothing uses what changed. */
export function sayInUse(d: SchemaDifference): { title: string; by: string } | null {
  const n = d.totals.in_use;
  if (!n) return null;
  const by = [...new Set(inUse(d).flatMap((o) => (o.used_by ?? []).map((u) => `the ${KINDS[u.kind]} “${u.name}”`)))];
  const some = by.length > 3 ? [...by.slice(0, 2), `${sayCount(by.length - 2)} more`] : by;
  return { title: `${plural(n, "removed or changed operation")} ${n === 1 ? "is" : "are"} in use.`, by: some.length ? `Used by: ${listed(some)}.` : "" };
}
