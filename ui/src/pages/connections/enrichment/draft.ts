import type { EnrichmentRule, RuleInput } from "@/api/admin/hooks/enrichmentRules";
import { fromParameter, namesIn, pathOf, toParameter } from "./fields";

// One rule as its form holds it, and as the server takes it (#3466).

export type Adds = "query" | "dataset" | "definition";

export interface RuleDraft {
  tool: string | null;
  /** The sample. It is not saved. */
  args: string;
  answer: string;
  when: "always" | "fields";
  fields: string[];
  adds: Adds;
  connection: string | null;
  sql: string;
  values: Record<string, string>;
  /** A reference of the catalog, or a field of the answer that holds one. */
  ref: string | null;
  as: string;
  name: string;
  on: boolean;
}

export const emptyRule = (): RuleDraft => ({ tool: null, args: "{}", answer: "", when: "always", fields: [], adds: "query", connection: null, sql: "", values: {}, ref: null, as: "", name: "", on: true });

const ACTIONS: Record<Adds, [source: string, operation: string]> = { query: ["trino", "query"], dataset: ["catalog", "get_dataset"], definition: ["catalog", "get_definition"] };
const addsOf = ({ operation }: RuleInput["enrich_action"]): Adds => (Object.keys(ACTIONS) as Adds[]).find((k) => ACTIONS[k][1] === operation) ?? "query";

const text = (v: unknown) => (typeof v === "string" ? v : "");
export const isField = (ref: string) => ref.startsWith("r:");
const refOf = (reference: string): string | null => {
  if (!reference) return null;
  return reference.startsWith("$.") ? `r:${pathOf(reference)}` : reference;
};

/** The first line of what a rule was described with, for one from before rules had names. */
export const nameOf = (r: Pick<EnrichmentRule, "name" | "description" | "tool_name">): string => r.name || (r.description ?? "").split("\n")[0]!.slice(0, 200) || `Rule for ${r.tool_name}`;

export function draftOf(r: EnrichmentRule): RuleDraft {
  const { connection, sql_template: sql, reference, ...values } = r.enrich_action.parameters ?? {};
  const paths = r.when_predicate.paths ?? [];
  return {
    ...emptyRule(),
    tool: r.tool_missing ? null : r.tool_name,
    when: r.when_predicate.kind === "response_contains" && paths.length ? "fields" : "always",
    fields: paths.map((p) => `r:${pathOf(p)}`),
    adds: addsOf(r.enrich_action), connection: text(connection) || null, sql: text(sql),
    values: Object.fromEntries(Object.entries(values).map(([k, v]) => [k, fromParameter(v)])),
    ref: refOf(text(reference)),
    as: r.merge_strategy.path || "enrichment", name: nameOf(r), on: r.enabled,
  };
}

function parametersOf(d: RuleDraft): Record<string, unknown> {
  if (d.adds !== "query") return { reference: d.ref && isField(d.ref) ? `$.response.${d.ref.slice(2)}` : d.ref };
  return { connection: d.connection, sql_template: d.sql.trim(), ...Object.fromEntries(namesIn(d.sql).map((n) => [n, toParameter(d.values[n] ?? "x:")])) };
}

export function sentOf(d: RuleDraft, old?: EnrichmentRule): RuleInput {
  const [source, operation] = ACTIONS[d.adds];
  return {
    tool_name: d.tool ?? "", name: d.name.trim(), description: old?.description ?? "", enabled: d.on,
    when_predicate: d.when === "fields" ? { kind: "response_contains", paths: d.fields.map((f) => `$.${f.slice(2)}`) } : { kind: "always" },
    enrich_action: { source, operation, parameters: parametersOf(d) },
    merge_strategy: { kind: "path", path: d.as.trim() },
  };
}

/** Fields that a lookup needs and that an answer may lack. */
export function mayLack(d: RuleDraft): string[] {
  if (d.when === "fields") return [];
  const used = d.adds === "query" ? namesIn(d.sql).map((n) => d.values[n] ?? "") : [d.ref ?? ""];
  return [...new Set(used.filter(isField))];
}

const READS = /^\s*(--[^\n]*\n\s*|\/\*[^]*?\*\/\s*)*(select|with|show|describe|values)\b/i;
const WRITES = /\b(insert\s+into|delete\s+from|drop\s+(table|view|schema)|create\s+(table|view|schema)|update\s+\S+\s+set|merge\s+into)\b/i;

/** What stands in the way of a query, or "". The server looks more closely. */
export function queryProblem(sql: string): string {
  const bare = sql.replace(/'(?:[^']|'')*'/g, "''");
  return READS.test(sql) && !/;\s*\S/.test(bare) && !WRITES.test(bare) ? "" : "Only one query that reads can be used here, such as SELECT.";
}

/** All that a test depends on. */
export const testedWith = ({ name: _name, on: _on, ...d }: RuleDraft): string => JSON.stringify(d);
/** All that is saved. */
export const savedWith = ({ args: _args, answer: _answer, ...d }: RuleDraft): string => JSON.stringify(d);

const inWords = (list: string[]) => list.map((f) => f.slice(2)).join(", ");
const ADDS: Record<Adds, string> = { query: "A query", dataset: "Facts of a data set", definition: "A definition" };

/** What a rule says, by the names that its form has. */
const SAYS: [label: string, of: (d: RuleDraft) => string][] = [
  ["Tool", (d) => d.tool ?? ""],
  ["When it applies", (d) => (d.when === "always" ? "Every answer" : `With ${inWords(d.fields)}`)],
  ["What it adds", (d) => ADDS[d.adds]],
  ["Connection", (d) => d.connection ?? ""],
  ["Query", (d) => d.sql],
  ["Values of the query", (d) => Object.entries(d.values).map(([name, from]) => `${name}: ${from.slice(2)}`).join(", ")],
  ["Data set or definition", (d) => (d.ref && isField(d.ref) ? d.ref.slice(2) : (d.ref ?? ""))],
  ["Name in the answer", (d) => d.as],
  ["Name of the rule", (d) => d.name],
  ["Turn it on", (d) => (d.on ? "On" : "Off")],
];

/** What somebody else saved, beside what the form began with. */
export const theirRule = (was: RuleDraft, theirs: RuleDraft) => SAYS.filter(([, of]) => of(was) !== of(theirs)).map(([label, of]) => ({ label, theirs: of(theirs) || "Nothing" }));
