import type { Asset, ProvenanceCall, ProvenanceCapture, ProvenanceToolCall } from "@/api/portal/types";
import { formatToolName } from "@/lib/formatToolName";

/** One query or request of an asset, with the session it was made in. */
export interface OneCall {
  key: string;
  call: ProvenanceCall;
  session?: string;
  /** The assistant said that the asset was built from it. */
  named: boolean;
}

/** What was asked for one version of an asset. */
export interface VersionCalls {
  key: string;
  version?: number;
  at?: string;
  /** More were made than are kept. */
  cut: boolean;
  calls: OneCall[];
}

/** What was sent, as a person would read it. */
export function sentText({ kind, statement, request, method, path, operation_id: operation, summary, tool }: ProvenanceCall): string {
  const said = kind === "sql" ? statement : kind === "api" ? request || [method, path].filter(Boolean).join(" ") || operation : summary;
  return said || operation || tool;
}

const LONG = 120;
const cut = (text: string) => (text.length > LONG ? `${text.slice(0, LONG - 1)}…` : text);

/** Why it was asked, or what was asked. What a tool was given, as JSON, is no title. */
export function callTitle(call: ProvenanceCall): string {
  if (call.purpose) return call.purpose;
  const sent = sentText(call);
  if (call.kind !== "tool") return cut(sent);
  return sent.startsWith("{") ? formatToolName(call.tool) : `${formatToolName(call.tool)}: ${cut(sent)}`;
}

const fromCapture = (c: ProvenanceCapture, at: number): VersionCalls => {
  const key = `${c.version ?? ""} ${c.captured_at} ${at}`;
  return { key, version: c.version, at: c.captured_at, cut: Boolean(c.truncated), calls: (c.calls ?? []).map((call, i) => ({ key: call.event_id ?? `${key} ${i}`, call, session: c.session_id, named: Boolean(call.cited || c.explicit) })) };
};

/** The oldest assets kept only the names of the tools and what they were given. */
const fromTool = (session?: string) => (t: ProvenanceToolCall, i: number): OneCall => {
  const sql = t.parameters?.sql;
  const what = typeof sql === "string" ? { kind: "sql" as const, statement: sql } : { kind: "tool" as const, summary: t.parameters && JSON.stringify(t.parameters, null, 2) };
  return { key: `${t.timestamp} ${i}`, session, named: false, call: { ...what, tool: t.tool_name, outcome: "success", timestamp: t.timestamp } };
};

/** What the asset read carries, newest version first. Later pages come newest first already. */
export function versionCalls(provenance: NonNullable<Asset["provenance"]>, more: ProvenanceCapture[]): VersionCalls[] {
  const held = [...(provenance.captures ?? [])].reverse();
  const all = [...held, ...more].map(fromCapture);
  const old = provenance.tool_calls ?? [];
  return old.length ? [...all, { key: "tools", cut: false, at: old[0]!.timestamp, calls: old.map(fromTool(provenance.session_id)) }] : all;
}
