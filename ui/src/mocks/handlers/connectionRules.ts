import { http, HttpResponse } from "msw";

import type { EnrichmentRule, RuleInput, RuleTrial, ServerTool } from "@/api/admin/hooks/enrichmentRules";
import { ago } from "../data/connectionStore";
import { mockRecentCalls } from "../data/connectionHandlerStore";
import { problem } from "./connectionList";

// The rules that add own data to the answers of the calendar server (#3466).

const ADMIN = "/api/v1/admin";
const RULES = `${ADMIN}/gateway/connections/:name/enrichment-rules`;
const MINE = /^(calendar|chat|old-chat|supplier-\d+)$/;
const LISA = "lisa.chang@example.com";

const EVENT = { id: "evt-2041", title: "Monthly review", start: "2026-12-28T10:00:00-06:00", store_id: 118, room: "2B", organizer: { name: "Marcus Webb", email: "marcus.webb@example.com" }, attendees: [{ name: "Dana Whitfield", email: "dana@example.com" }, { name: "Lee Osei", email: "lee.osei@example.com" }] };
const TOOLS: [string, string, ServerTool["effect"], unknown][] = [
  ["list_events", "Lists the events of a calendar between two days.", "reads", { total: 2, events: [EVENT, { ...EVENT, id: "evt-2042", title: "Stock count", store_id: 204 }] }],
  ["get_event", "Reads one event.", "reads", EVENT],
  ["create_event", "Adds an event.", "adds", { id: "evt-2050", status: "created" }],
  ["update_event", "Changes an event.", "changes", { ...EVENT, room: "3A" }],
  ["delete_event", "Deletes an event.", "changes", { deleted: true }],
  ["list_calendars", "Lists the calendars.", "reads", { calendars: [{ id: "cal-1", name: "Stores, north", region: "North" }] }],
  ["find_free_time", "Finds a time when everybody is free.", "reads", { free: [{ start: "2026-12-28T13:00:00-06:00" }] }],
  ["invite", "Invites a person to an event.", "unstated", { invited: true }],
  ["answer_invitation", "Accepts or declines an invitation.", "changes", { status: "accepted" }],
];

let next = 1;
const rule = (id: string, tool: string, name: string, more: Partial<EnrichmentRule>): EnrichmentRule => ({
  id, tool_name: `calendar__${tool}`, name, description: "", enabled: true, version: "1", created_by: LISA, created_at: ago(61_000), updated_by: LISA, updated_at: ago(5760),
  when_predicate: { kind: "always" }, enrich_action: { source: "trino", operation: "query", parameters: {} }, merge_strategy: { kind: "path", path: "store" }, ...more,
});
const query = (sql_template: string, values: Record<string, unknown> = {}) => ({ source: "trino", operation: "query", parameters: { connection: "warehouse", sql_template, ...values } });
const has = (...paths: string[]) => ({ kind: "response_contains", paths });

const START = (): Record<string, EnrichmentRule[]> => ({
  calendar: [
    rule("en-1", "get_event", "Store of the event", { when_predicate: has("$.store_id"), enrich_action: query("SELECT name, region, manager\nFROM hive.sales.stores\nWHERE id = :store_id", { store_id: "$.response.store_id" }) }),
    rule("en-2", "get_event", "Orders of the first attendee", { when_predicate: has("$.attendees[0].email"), enrich_action: query("SELECT count(*) AS orders, max(day) AS last_order\nFROM hive.sales.orders\nWHERE email = :email", { email: "$.response.attendees[0].email" }), merge_strategy: { kind: "path", path: "orders" } }),
    rule("en-3", "list_calendars", "What a region is", { enabled: false, enrich_action: { source: "catalog", operation: "get_definition", parameters: { reference: "mcp:glossary_term:region" } }, merge_strategy: { kind: "path", path: "region_definition" } }),
    rule("en-4", "find_free_time", "Mark the search", { enabled: false, off_reason: "the query cannot be used: only a single read-only statement is allowed, such as SELECT", enrich_action: query("INSERT INTO hive.audit.searches VALUES (:people)", { people: "$.args.people" }), merge_strategy: { kind: "path", path: "marked" } }),
    rule("en-5", "read_event", "", { description: "Adds the name of the room", tool_missing: true, enrich_action: query("SELECT name FROM hive.sales.rooms WHERE id = :room", { room: "$.response.room" }), merge_strategy: { kind: "path", path: "room_name" } }),
  ],
});
let rules = START();

export function resetMockRules(): void {
  rules = START();
  next = 1;
}

const of = (name: string) => (rules[name] ??= []);
const writes = ({ enrich_action: { parameters } }: RuleInput) => /\b(insert|delete|update|drop)\b/i.test(String(parameters?.sql_template ?? ""));
const REFUSED = "the query cannot be used: only a single read-only statement is allowed, such as SELECT";

const valueOf = (from: Record<string, unknown>, path: unknown): unknown =>
  typeof path === "string" && path.startsWith("$.") ? path.slice(2).replace(/\[(\d+)\]/g, ".$1").split(".").reduce<unknown>((v, k) => (v as Record<string, unknown> | undefined)?.[k], from) : path;

const FOUND: Record<string, unknown[]> = { stores: [{ name: "Harbor Street", region: "North", manager: "Priya Shah" }], orders: [{ orders: 14, last_order: "2026-12-18" }], rooms: [], many: Array.from({ length: 1000 }, (_, i) => ({ name: `Store ${i + 1}`, region: "North" })) };

function tried({ rule: r, args, response, user }: { rule: RuleInput; args: unknown; response: unknown; user: unknown }): RuleTrial {
  const missing = r.when_predicate.kind === "response_contains" ? (r.when_predicate.paths ?? []).filter((p) => valueOf(response as Record<string, unknown>, p) === undefined) : [];
  if (missing.length) return { applies: false, missing, duration_ms: 1, response };
  const { connection: _connection, sql_template: sql, reference, ...values } = r.enrich_action.parameters ?? {};
  const sent = Object.fromEntries(Object.entries(values).map(([k, v]) => [k, valueOf({ args, response, user }, v)]));
  const base = { applies: true, name: r.merge_strategy.path, duration_ms: 120, values: sent };
  const empty = Object.keys(sent).find((k) => sent[k] === undefined);
  if (empty) return { ...base, has_added: false, error: `The answer has no field for :${empty}.`, response };
  const table = /from\s+(?:\w+\.)*(\w+)/i.exec(String(sql ?? ""))?.[1] ?? "";
  if (sql && !FOUND[table]) return { ...base, has_added: false, error: `The table “${table}” does not exist.`, response };
  const added = sql ? FOUND[table]! : { name: String(reference), description: "All stores with their region and manager", owners: ["Priya Shah"] };
  const name = r.merge_strategy.path!;
  return { ...base, added, has_added: true, rows: Array.isArray(added) ? added.length : undefined, replaces: name in (response as object), response: { ...(response as object), [name]: added } };
}

mockRecentCalls.calendar = [
  { id: "call-c1", at: ago(38), person: LISA, persona: "analyst", tool: "calendar__get_event", operation: "get_event", line: "event_id: evt-2041", result: "worked", values_kept: true, sent: { event_id: "evt-2041" } },
  { id: "call-c2", at: ago(310), person: "david.park@example.com", persona: "analyst", tool: "calendar__get_event", operation: "get_event", line: "event_id: evt-1987", result: "worked", values_kept: true, sent: { event_id: "evt-1987" } },
];

const bare = (tool: unknown) => String(tool).replace("calendar__", "");

export const connectionRuleHandlers = [
  http.get(RULES, ({ params }) => (MINE.test(String(params.name)) ? HttpResponse.json(of(String(params.name))) : undefined)),
  http.post(`${RULES}/test`, async ({ request }) => {
    const body = (await request.json()) as Parameters<typeof tried>[0];
    return writes(body.rule) ? problem(400, REFUSED) : HttpResponse.json(tried(body));
  }),
  http.post(RULES, async ({ params, request }) => {
    const body = (await request.json()) as RuleInput;
    if (writes(body)) return problem(400, REFUSED);
    const made: EnrichmentRule = { ...body, id: `en-new-${next++}`, version: "1", created_by: "sarah.chen@example.com", created_at: ago(0), updated_by: "sarah.chen@example.com", updated_at: ago(0) };
    of(String(params.name)).push(made);
    return HttpResponse.json(made, { status: 201 });
  }),
  http.put(`${RULES}/:id`, async ({ params, request }) => {
    const one = of(String(params.name)).find((r) => r.id === params.id);
    if (!one) return MINE.test(String(params.name)) ? problem(404, "There is no such rule.") : undefined;
    const body = (await request.json()) as RuleInput;
    if (body.enabled && writes(body)) return problem(400, REFUSED);
    if (request.headers.get("If-Match") !== `"${one.version}"`) return problem(409, "Somebody changed this rule.", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: LISA, changed_at: ago(1) });
    Object.assign(one, body, { version: String(Number(one.version) + 1), updated_by: "sarah.chen@example.com", updated_at: ago(0), off_reason: undefined, tool_missing: false });
    return HttpResponse.json(one);
  }),
  http.delete(`${RULES}/:id`, ({ params }) => {
    const name = String(params.name);
    if (!MINE.test(name)) return undefined;
    rules[name] = of(name).filter((r) => r.id !== params.id);
    return new HttpResponse(null, { status: 204 });
  }),
  http.get(`${ADMIN}/tools/list`, ({ request }) => {
    if (new URL(request.url).searchParams.get("f.conn") !== "calendar") return undefined;
    const items = TOOLS.map(([name, description, effect]) => ({ name: `calendar__${name}`, title: name, description, effect, kind: "mcp", connection: "calendar", calls: 0, failed: 0, held: 0, personas: 2 }));
    return HttpResponse.json({ items, total: items.length, all: items.length, page: 1, per_page: 200, filters: {}, counted: true, personas_total: 4, read_only: false });
  }),
  http.post(`${ADMIN}/tools/:name/try`, async ({ params, request }) => {
    const tool = TOOLS.find(([name]) => name === bare(params.name));
    if (!tool || !String(params.name).startsWith("calendar__")) return undefined;
    const { arguments: args } = (await request.json()) as { arguments: Record<string, unknown> };
    if (tool[0] === "get_event" && !args.event_id) return HttpResponse.json({ outcome: "failed", message: "Event not found", content: [], took_ms: 40 });
    return HttpResponse.json({ outcome: "worked", structured: tool[3], content: [], took_ms: 80 });
  }),
];
