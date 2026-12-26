import type { SessionKind, SessionPage, SessionRow, SessionStep } from "@/api/portal/hooks/sessions";
import type { AuditEvent } from "@/api/admin/types";
import { isHeld } from "@/lib/heldCall";
import { mockAssets } from "./assets";
import { mockAuditEvents } from "./audit";
import { mockCallRecords } from "./calls";
import { mockInsights, savedIn } from "./insights";
import { mockTitleOf } from "./toolStore";

// The mock sessions are the recorded events that share a session number, as on
// the server, so that the events, the calls and the sessions agree.

export const KEPT_DAYS = 90;

function kindOf(id: string): SessionKind {
  if (id.startsWith("dps_")) return "agent";
  if (id.startsWith("dpp_")) return "portal";
  return id.startsWith("dpx_") ? "script" : "transport";
}

/** What it was about: the first reason that was given, else what is known. */
function titleOf(kind: SessionKind, events: AuditEvent[]): Pick<SessionRow, "title" | "title_from"> {
  const [first] = events;
  const purpose = events.find((e) => e.purpose)?.purpose;
  if (kind === "script") return { title: first!.user_id.replace(/^script:/, ""), title_from: "script" };
  if (kind === "portal") return { title: `Tried the tool “${mockTitleOf(first!.tool_name)}”`, title_from: "tried" };
  return purpose ? { title: purpose, title_from: "purpose" } : { title: `Began with “${mockTitleOf(first!.tool_name)}”, no purpose given`, title_from: "tool" };
}

const savedAssets = (id: string) => mockAssets.filter((a) => a.session_id === id).map(({ id: asset, name, content_type, current_version, created_at, deleted_at }) => ({ id: asset, name, content_type, version: current_version, created_at, deleted_at }));
/** A session lists its insights with the words they are stored with. */
const STORED = { waiting: "pending", approved: "approved", applied: "applied", declined: "rejected", outdated: "superseded" } as const;
const savedInsights = (id: string) => mockInsights().filter((i) => savedIn(i.id) === id).map((i) => ({ id: i.id, category: i.kind, text: i.text, status: STORED[i.status], created_at: i.found_at }));

function rowOf(id: string, events: AuditEvent[]): SessionRow {
  const kind = kindOf(id);
  const first = events[0]!;
  return {
    id, kind, ...titleOf(kind, events), running: false,
    person: /^(apikey|script):/.test(first.user_id) ? first.user_id : first.user_email || first.user_id,
    persona: first.persona,
    started_at: first.timestamp,
    last_active_at: events[events.length - 1]!.timestamp,
    calls: events.length,
    failed: events.filter((e) => !e.success && !isHeld(e)).length,
    assets: savedAssets(id).filter((a) => !a.deleted_at).length,
    insights: savedInsights(id).length,
  };
}

const events = new Map<string, AuditEvent[]>();
for (const event of [...mockAuditEvents].sort((a, b) => Date.parse(a.timestamp) - Date.parse(b.timestamp))) {
  if (event.session_id) events.set(event.session_id, [...(events.get(event.session_id) ?? []), event]);
}

/** The last active first. The newest run of an automation has not ended. */
export const mockSessions: SessionRow[] = [...events].map(([id, of]) => rowOf(id, of)).sort((a, b) => Date.parse(b.last_active_at) - Date.parse(a.last_active_at));
const newestRun = mockSessions.find((s) => s.kind === "script");
if (newestRun) newestRun.running = true;

const distinct = (values: (string | undefined)[]) => [...new Set(values.filter((v): v is string => Boolean(v)))].sort();

export function mockSessionPage(row: SessionRow): SessionPage {
  const of = events.get(row.id)!;
  return {
    ...row,
    tools: distinct(of.map((e) => e.tool_name)),
    connections: distinct(of.map((e) => e.connection)),
    saved_assets: savedAssets(row.id),
    saved_insights: savedInsights(row.id),
    retention_days: KEPT_DAYS,
    script: row.kind === "script" ? { id: "script-001", name: row.title, version: 3, status: row.running ? "running" : "succeeded" } : undefined,
  };
}

/** What was done in a session, in order. */
export const mockSteps = (id: string): SessionStep[] =>
  (events.get(id) ?? []).map((e, i) => ({
    event_id: e.id,
    call_id: mockCallRecords.find((c) => c.event_id === e.id)?.id,
    at: e.timestamp,
    tool: e.tool_name,
    tool_title: mockTitleOf(e.tool_name),
    purpose: e.purpose || undefined,
    connection: e.connection || undefined,
    failed: !e.success && !isHeld(e),
    held: isHeld(e),
    error: e.error_message || undefined,
    duration_ms: e.duration_ms,
    line: kindOf(id) === "script" ? 12 + i * 3 : undefined,
  }));
