import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { apiFetch, apiFetchAt } from "../client";
import { CONNECTIONS } from "./connectionList";

// The rules that add own data to the answers of an MCP server (#3466).

export interface RuleInput {
  tool_name: string;
  name?: string;
  description?: string;
  enabled: boolean;
  /** "always", or "response_contains" with the fields that have to be there. */
  when_predicate: { kind?: string; paths?: string[] };
  enrich_action: { source: string; operation: string; parameters?: Record<string, unknown> };
  merge_strategy: { kind?: string; path?: string };
}

export interface EnrichmentRule extends RuleInput {
  id: string;
  version?: string;
  created_by?: string;
  created_at?: string;
  updated_by?: string;
  updated_at?: string;
  /** The server has no such tool any more. */
  tool_missing?: boolean;
  /** Why the platform turned it off. Empty when a person did. */
  off_reason?: string;
}

export interface RuleTrial {
  applies: boolean;
  /** The fields the answer lacks, when it does not apply. */
  missing?: string[];
  name?: string;
  added?: unknown;
  has_added?: boolean;
  rows?: number;
  /** The answer already has a field of this name. */
  replaces?: boolean;
  values?: Record<string, unknown>;
  warnings?: string[];
  duration_ms: number;
  error?: string;
  response?: unknown;
}

/** What a tool may do to data, by what it says of itself. */
export type ToolEffect = "reads" | "adds" | "changes" | "unstated";

export interface ServerTool {
  name: string;
  title?: string;
  description?: string;
  effect: ToolEffect;
}

export interface TryAnswer {
  outcome: "worked" | "failed" | "refused" | "held";
  message?: string;
  content?: { type: string; text?: string }[];
  structured?: unknown;
}

const rulesPath = (name: string, rest = "") => `/gateway/connections/${encodeURIComponent(name)}/enrichment-rules${rest}`;
const keyOf = (name: string) => [...CONNECTIONS, "mcp", name, "rules"];

export const readRules = (name: string) => apiFetch<EnrichmentRule[] | null>(rulesPath(name)).then((all) => all ?? []);
export const useRules = (name: string, enabled = true) => useQuery({ queryKey: keyOf(name), queryFn: () => readRules(name), enabled });

export const inputOf = ({ tool_name, name, description, enabled, when_predicate, enrich_action, merge_strategy }: EnrichmentRule): RuleInput => ({ tool_name, name, description, enabled, when_predicate, enrich_action, merge_strategy });

export const addRule = (connection: string, rule: RuleInput) => apiFetch<EnrichmentRule>(rulesPath(connection), { method: "POST", body: JSON.stringify(rule) });
export const changeRule = (connection: string, { id, version }: Pick<EnrichmentRule, "id" | "version">, rule: RuleInput) =>
  apiFetch<EnrichmentRule>(rulesPath(connection, `/${encodeURIComponent(id)}`), { method: "PUT", headers: basedOn(version), body: JSON.stringify(rule) });
export const deleteRule = (connection: string, id: string) => apiFetch<void>(rulesPath(connection, `/${encodeURIComponent(id)}`), { method: "DELETE" });
export const tryRule = (connection: string, body: { rule: RuleInput; args: unknown; response: unknown; user: { id: string; email: string } }) =>
  apiFetch<RuleTrial>(rulesPath(connection, "/test"), { method: "POST", body: JSON.stringify(body) });

/** Does something to the rules, then reads them again. */
export function useRuleChange(connection: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (change: () => Promise<unknown>) => change(),
    onSettled: () => Promise.all([keyOf(connection), ["enrichment-rules", connection]].map((queryKey) => qc.invalidateQueries({ queryKey }))),
  });
}

/** The tools of one MCP server, with what each may do. */
export const useServerTools = (connection: string) =>
  useQuery({
    queryKey: ["tools", "of-connection", connection],
    queryFn: () => apiFetch<{ items: ServerTool[] | null }>(`/tools/list?${new URLSearchParams([["f.kind", "mcp"], ["f.conn", connection], ["per_page", "200"]])}`).then((a) => a.items ?? []),
  });

/** Calls a tool as an administrator. */
export const callTool = (tool: string, args: unknown) => apiFetch<TryAnswer>(`/tools/${encodeURIComponent(tool)}/try`, { method: "POST", body: JSON.stringify({ arguments: args }) });

export interface CatalogThing {
  reference?: string;
  name: string;
  description?: string;
  kind?: string;
  connection?: string;
}

const PORTAL = "/api/v1/portal/catalog";
const LIMIT = "50";

export const findDatasets = (q: string, signal: AbortSignal) =>
  apiFetchAt<{ results: CatalogThing[] | null }>(PORTAL, `/datasets?${new URLSearchParams({ q, limit: LIMIT })}`, { signal }).then((a) => a.results ?? []);
export const findDefinitions = (q: string, signal: AbortSignal) =>
  apiFetchAt<{ items: CatalogThing[] | null; total: number }>(PORTAL, `/definitions/list?${new URLSearchParams({ q, per_page: LIMIT })}`, { signal }).then((a) => a.items ?? []);
