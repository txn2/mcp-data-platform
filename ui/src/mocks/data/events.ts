import type { EventPage, EventResult } from "@/api/admin/hooks/events";
import type { AuditEvent } from "@/api/admin/types";
import { isHeld } from "@/lib/heldCall";
import { mockAuditEvents } from "./audit";

// The recorded events as the Dashboard's list has them (#3439): the shared
// ones of the last week, and the same weeks before it with fewer in each.

export type MockEvent = Omit<EventPage, "place">;

const WEEK = 7 * 24 * 60 * 60_000;
const WEEKS = 12;

const TITLES: Record<string, string> = {
  trino_query: "Run a query", trino_describe_table: "Describe a table", trino_browse: "Browse the warehouse", trino_explain: "Explain a query", trino_execute: "Change data",
  trino_export: "Export a query", api_invoke_endpoint: "Call an API", api_export: "Export from an API", search: "Search", fetch: "Fetch", s3_list: "List files", s3_object: "Read or write a file",
  save_asset: "Save an asset", run_script: "Run an automation", platform_info: "About the platform", manage_table: "Register a table",
};

const KINDS: Record<string, string> = {
  search: "Search", trino: "Databases", s3: "File storage", knowledge: "Knowledge", portal: "Assets and files", api: "APIs", graphql: "GraphQL", postgres: "Databases of applications", platform: "Platform", mcp: "Connected servers",
};

const SOURCES: Record<string, string> = { mcp: "Assistants", script: "Scripts", portal: "The portal", admin: "The portal", endpoint: "Endpoints", rest: "Other programs" };

/** What the platform records for a failure, by what its message says. */
const CATEGORIES: [RegExp, string][] = [
  [/does not exist|not found|NoSuch/i, "not_found"],
  [/not reachable by this persona/i, "authorization_denied"],
  [/permission|AccessDenied/i, "upstream_4xx"],
  [/exceeded|unavailable|SlowDown|timed? ?out/i, "upstream_5xx"],
];

const REASONS: Record<string, [value: string, name: string]> = {
  not_found: ["not_found", "Not found"],
  authorization_denied: ["persona", "Not allowed for this persona"],
  upstream_4xx: ["refused", "Refused by the connected system"],
  upstream_5xx: ["system", "The connected system failed"],
  tool_error: ["tool", "The tool reported an error"],
  search_required: ["search", "Search was not used first"],
  approval_required: ["approval", "Needs an approval first"],
};
const OTHER: [string, string] = ["other", "Another reason"];

const resultOf = (e: AuditEvent): EventResult => (e.success ? "worked" : isHeld(e) ? "waited" : "failed");
const categoryOf = (e: AuditEvent) => (e.error_category && e.error_category !== "tool_error" ? e.error_category : (CATEGORIES.find(([says]) => says.test(e.error_message ?? ""))?.[1] ?? "tool_error"));

export function mockEventOf(event: AuditEvent & { event_kind?: string }): MockEvent {
  const result = resultOf(event);
  const category = result === "worked" ? "" : categoryOf(event);
  const [reason, reason_name] = category ? (REASONS[category] ?? OTHER) : [];
  const kind = event.toolkit_kind || "platform";
  return {
    id: event.id, at: event.timestamp, tool: event.tool_name, title: TITLES[event.tool_name] ?? event.tool_name, gone: event.tool_name === "trino_explain", result,
    person: event.user_id, persona: event.persona, purpose: event.purpose || undefined, reason, reason_name, error: result === "failed" ? event.error_message?.slice(0, 500) : undefined, connection: event.connection || undefined, took_ms: event.duration_ms,
    api_key: event.user_id.startsWith("apikey:") ? event.user_id.slice("apikey:".length) : undefined,
    source: event.source === "admin" ? "portal" : event.source, source_name: SOURCES[event.source] ?? event.source, kind, kind_name: KINDS[kind] ?? kind, background: event.enrichment_applied,
    session: event.session_id || undefined, approval_id: result === "waited" ? "apr-101" : undefined,
    event: { event_kind: event.tool_name.startsWith("api_") ? "apigateway_invoke" : "mcp_tool_call", ...event, error_category: category },
  };
}

/** Two calls that waited for a person: nothing ran, so they took no time. */
const waited = (week: AuditEvent[]) =>
  week.filter((e) => e.tool_name === "api_invoke_endpoint" && e.success).slice(-3, -1).map((e, i) => ({ ...e, id: `evt-waited-${i + 1}`, success: false, duration_ms: 0, error_category: "input_required", error_message: "This call needs an approval first." }));

function build(): MockEvent[] {
  const now = Date.now();
  const week = mockAuditEvents.filter((e) => Date.parse(e.timestamp) <= now);
  const earlier = Array.from({ length: WEEKS }, (_, w) =>
    week.filter((_, i) => i % (w % 3 === 0 ? 2 : 3) === 0).map((e) => ({ ...e, id: `${e.id}-w${w + 1}`, session_id: e.session_id && `${e.session_id}-w${w + 1}`, timestamp: new Date(Date.parse(e.timestamp) - (w + 1) * WEEK).toISOString() })),
  );
  return [...week, ...waited(week), ...earlier.flat()].map(mockEventOf).sort((a, b) => b.at.localeCompare(a.at));
}

let events: MockEvent[] | undefined;
export const mockEvents = (): MockEvent[] => (events ??= build());
