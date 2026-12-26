import type { EnrichmentRule } from "@/api/admin/hooks/enrichmentRules";
import { listed } from "@/lib/peopleWords";
import { capital } from "@/lib/scheduleWords";
import { plural } from "@/lib/values";
import { draftOf, isField, nameOf } from "./draft";

// A rule in words (#3466).

const THINGS = { dataset: "Dataset", definition: "Definition" };
/** "mcp:dataset:(trino,warehouse,sales.stores)" ends in what people know. */
const lastOf = (reference: string) => reference.replace(/\)$/, "").split(/[,:]/).pop() || reference;

export function sayAdds(r: EnrichmentRule): string {
  const d = draftOf(r);
  if (d.adds === "query") return d.connection ? `Query on ${d.connection}` : "Query";
  const ref = d.ref ?? "";
  return isField(ref) ? `${THINGS[d.adds]} from ${ref.slice(2)}` : `${THINGS[d.adds]} ${lastOf(ref)}`;
}

export function sayApplies(r: EnrichmentRule): string {
  const { when, fields } = draftOf(r);
  if (when === "always") return "All responses";
  const names = fields.map((f) => f.slice(2));
  return `Responses with ${names.length > 3 ? `${names.slice(0, 2).join(", ")} and ${plural(names.length - 2, "other field")}` : listed(names)}`;
}

export const bareTool = (connection: string, tool: string) => tool.replace(`${connection}__`, "");

/** Another rule that is on for the same tool and adds under the same name. */
export const twinOf = (r: EnrichmentRule, all: EnrichmentRule[]) => all.find((x) => x.id !== r.id && x.enabled && r.enabled && x.tool_name === r.tool_name && x.merge_strategy.path === r.merge_strategy.path);

/** Why a rule was turned off, as the server gives it, with what to do. */
export const sayOff = (reason: string) => `${capital(reason.replace(/\.?$/, "."))} Correct the query, then turn the rule on.`;

export interface Trouble { tone: "error" | "warn"; title: string; text: string }

/** What is wrong with a rule, and what to do about it. */
export function troubleOf(r: EnrichmentRule, all: EnrichmentRule[], connection: string): Trouble | null {
  if (r.off_reason) return { tone: "warn", title: "This rule was turned off automatically.", text: sayOff(r.off_reason) };
  if (r.tool_missing) return { tone: "error", title: `The tool ${bareTool(connection, r.tool_name)} no longer exists in ${connection}.`, text: "The rule has no effect. Choose another tool, or delete the rule." };
  const twin = twinOf(r, all);
  return twin ? { tone: "warn", title: `“${nameOf(twin)}” also uses the name ${r.merge_strategy.path}.`, text: "One rule overwrites the data of the other. Change one of the names." } : null;
}

/** The ones that the portal turned off, then the ones without a tool, then the rest as they run. */
export const inOrder = (all: EnrichmentRule[]) => [...all.filter((r) => r.off_reason), ...all.filter((r) => !r.off_reason && r.tool_missing), ...all.filter((r) => !r.off_reason && !r.tool_missing)];
