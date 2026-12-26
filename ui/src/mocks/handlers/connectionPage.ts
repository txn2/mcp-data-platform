import { http, HttpResponse } from "msw";

import type { CalledPath, ConnectionUse, OAuthRegistration, ReadMark, SignInEvent, SignInHistory } from "@/api/admin/hooks/connectionPage";
import { ago, findMockConnection, mockEffectiveConnections, touchMockConnection, type MockConnection } from "../data/connectionStore";
import { mockTools } from "../data/system";
import { named, problem } from "./connectionList";

// The page of one connection (#3462): what uses it, its settings, its sign-in
// and the operations of an API that only read.

const ADMIN = "/api/v1/admin";
const AT = `${ADMIN}/connection-instances/:kind/:name`;
/** Who is signed in to the mock portal. */
const ME = "sarah.chen@example.com";
const OAUTH = `${ADMIN}/connections/:kind/:name`;

const usedBy = (kind: ConnectionUse["kind"], id: string, name: string, operations: string[] = [], more: Partial<ConnectionUse> = {}): ConnectionUse => ({ kind, id, name, operations, href: `/portal/${{ automation: "automations", endpoint: "endpoints", prompt: "prompts" }[kind as string] ?? "applications"}/${id}`, ...more });

const LONG = "Compare the sales, the stock and the returns of all regions and stores with the same week of the year before";
const USES: Record<string, ConnectionUse[]> = {
  shop: [
    usedBy("automation", "5b0c", "Weekly returns", ["searchOrders", "getOrder"]), usedBy("endpoint", "77ac", "Order lookup", ["getOrder"]), usedBy("automation", "9d21", "Refund a customer", ["createRefund"]),
    usedBy("prompt", "p-31", "Which orders are late?", ["searchOrders"]), usedBy("automation", "1f0e", "Store opening hours", ["listStores"]), usedBy("handler", "h-1", "refund-limit", ["refund*"], { href: undefined }),
    ...Array.from({ length: 24 }, (_, i) => usedBy("automation", `r-${i}`, `Report of store ${i + 1}`, ["searchOrders", "getOrder", "listStores", "listCustomers", "getCustomer", "listReturns"])),
  ],
  warehouse: [usedBy("automation", "a-1", "Weekly sales by store", [], { reads: true }), usedBy("automation", "a-2", "Stock below the limit", [], { reads: true }), usedBy("endpoint", "e-1", "Sales of a store", [], { reads: true }), usedBy("prompt", "p-1", "Compare two weeks", [], { reads: true }), usedBy("table", "t-1", LONG, [], { reads: true, writes: true, href: undefined })],
  reports: [usedBy("automation", "a-1", "Weekly sales by store", [], { writes: true }), usedBy("automation", "a-4", "Clean up old exports", [], { reads: true, writes: true })],
  calendar: [usedBy("automation", "a-7", "Plan the week", ["list_events", "create_event"]), usedBy("prompt", "p-9", "Who works on Friday?", ["list_events"])],
  crm: [usedBy("prompt", "p-5", "Notes of a customer", ["customer", "notes"])],
  "store-app": [usedBy("endpoint", "e-8", "Take an order", [], { reads: true, writes: true }), usedBy("automation", "a-9", "Remind about pick-up", [], { reads: true })],
};

let events: Record<string, SignInEvent[]> = {};
let clients: Record<string, OAuthRegistration> = {};
let marks: Record<string, ReadMark[]> = {};
let next = 1;

export function resetMockConnectionPages(): void {
  events = {};
  clients = {
    "mcp/calendar": { method: "registered", issuer: "https://login.calendar.example.com", client_id: "c-8f41d0-2b77-4c15-9a01", registered_at: ago(44_010), registered_by: "lisa.chang@example.com", secret_expires_at: new Date(Date.now() + 190 * 86_400_000).toISOString() },
    "mcp/old-chat": { method: "registered", issuer: "https://login.chat.example.com", client_id: "c-19ae53", registered_at: ago(90_000), registered_by: "sarah.chen@example.com", needs_registration: true },
  };
  marks = {
    shop: [
      { method: "POST", path: "/orders/search", added_by: "sarah.chen@example.com", added_at: ago(20_000), calls: 214, gone: false },
      { method: "POST", path: "/customers/lookup", added_by: "lisa.chang@example.com", added_at: ago(19_100), calls: 38, gone: true },
    ],
  };
}
resetMockConnectionPages();

const event = (type: string, kind: SignInEvent["kind"], minutes: number, more: Partial<SignInEvent> = {}): SignInEvent => ({ id: `ev-${next++}`, type, kind, at: ago(minutes), count: 1, ...more });

/** What happened to the sign-in of one connection, as its state says. */
function historyOf(c: MockConnection): SignInEvent[] {
  if (events[c.id]) return events[c.id]!;
  const s = c.sign_in;
  if (!s || s.state === "never") return (events[c.id] = []);
  const start = [event("connect_completed", "signed_in", 44_000, { by: s.by, service: s.service }), event("connect_started", "other", 44_002, { by: s.by, service: s.service })];
  const renewed = event("refresh_succeeded", "renewed", s.state === "ok" ? 26 : 246, { since: ago(43_000), count: 712, service: s.service });
  const last: Record<string, SignInEvent[]> = {
    ended: [event("token_deleted_revoked", "ended", 185), event("refresh_failed_revoked", "failed", 185, { reason: s.reason })],
    not_renewed: [event("refresh_failed_transient", "failed", 5, { since: ago(10), count: 2, reason: s.reason })],
  };
  return (events[c.id] = [...(last[s.state] ?? []), renewed, ...start]);
}

const signedInNow = (c: MockConnection) => {
  const by = ME;
  c.sign_in = { state: "ok", service: c.sign_in?.service ?? "login.example.com", by, at: ago(0), renewed_at: ago(0), ends_at: new Date(Date.now() + 180 * 86_400_000).toISOString(), ends_soon: false, renews: true };
  c.problems = c.problems.filter((p) => p.state !== "sign_in" && p.state !== "not_renewed" && p.state !== "down");
  events[c.id] = [event("connect_completed", "signed_in", 0, { by }), event("connect_started", "other", 0, { by }), ...historyOf(c)];
};

const PATHS: CalledPath[] = [
  { method: "POST", path: "/orders/search", calls: 214, described: true, marked: true },
  { method: "POST", path: "/customers/lookup", calls: 38, described: false, marked: true },
  { method: "POST", path: "/reports/7/search", calls: 12, described: false, marked: false },
  { method: "PATCH", path: "/orders/4711", calls: 6, described: true, marked: false },
  { method: "PATCH", path: "/orders/4712", calls: 3, described: true, marked: false },
];

export const connectionPageHandlers = [
  http.get(`${ADMIN}/connection-instances/effective`, () => HttpResponse.json(mockEffectiveConnections())),

  http.get(`${AT}/uses`, ({ params }) => {
    const data = USES[String(params.name)] ?? [];
    const hidden = params.name === "shop" ? 2 : 0;
    return HttpResponse.json({ data, total: data.length + hidden, hidden });
  }),

  http.post(`${AT}/remove-unused`, ({ params, request }) => {
    const connection = named(params);
    if (!connection) return problem(404, "there is no such connection");
    if (request.headers.get("If-Match")?.replace(/"/g, "") !== connection.version) return problem(409, "somebody changed the connection meanwhile");
    if (connection.unused.length === 0) return problem(409, "there is nothing to remove");
    for (const key of connection.unused) delete connection.config[key];
    connection.unused = [];
    touchMockConnection(connection, ME);
    return HttpResponse.json({ kind: connection.kind, name: connection.name, config: connection.config, version: connection.version });
  }),

  http.get(`${OAUTH}/oauth-status`, ({ params }) => {
    const connection = named(params);
    if (!connection) return problem(404, "there is no such connection");
    const signIn = connection.sign_in;
    return HttpResponse.json({ configured: Boolean(signIn), token_acquired: signIn?.state === "ok", registration: clients[connection.id] ?? null, pkce_off: connection.name === "invoices" });
  }),

  http.get(`${OAUTH}/sign-in-history`, ({ params }) => {
    const connection = named(params);
    if (!connection) return problem(404, "there is no such connection");
    const items = historyOf(connection);
    return HttpResponse.json({ items, total: items.length, all: items.length, filters: {}, page: 1, per_page: 100, whole: true } satisfies SignInHistory & Record<string, unknown>);
  }),

  // There is no service to go to: the person is back at once, signed in.
  http.post(`${OAUTH}/oauth-start`, async ({ params, request }) => {
    const connection = named(params);
    if (!connection) return problem(404, "there is no such connection");
    const { return_url: back = `/portal/admin/connections/${connection.id}/sign-in` } = (await request.json()) as { return_url?: string };
    if (connection.name === "maps") return HttpResponse.json({ authorization_url: "login.maps.example.com" });
    signedInNow(connection);
    return HttpResponse.json({ authorization_url: `${globalThis.location?.origin ?? "http://portal.example.com"}${back}?signed_in=1`, state: "mock", redirect_uri: `${globalThis.location?.origin ?? ""}/api/v1/admin/oauth/callback`, expires_at: new Date(Date.now() + 600_000).toISOString() });
  }),

  http.post(`${OAUTH}/reacquire-oauth`, ({ params }) => {
    const connection = named(params);
    if (!connection?.sign_in) return problem(404, "there is no such connection");
    if (connection.sign_in.state === "not_renewed" && connection.name === "invoices") return problem(503, "temporarily_unavailable");
    connection.sign_in.renewed_at = ago(0);
    events[connection.id] = [event("refresh_succeeded", "renewed", 0, { by: ME }), ...historyOf(connection)];
    return HttpResponse.json({ token_acquired: true });
  }),

  http.post(`${OAUTH}/register-oauth`, ({ params }) => {
    const connection = named(params);
    if (!connection?.sign_in) return problem(404, "there is no such connection");
    if (!clients[connection.id]) return problem(409, "The client of this connection was entered by hand");
    clients[connection.id] = { method: "registered", client_id: `c-b7726e-${next++}`, registered_at: ago(0), registered_by: ME };
    connection.sign_in = { ...connection.sign_in, state: "never", at: undefined, renewed_at: undefined };
    connection.problems = [{ state: "sign_in", reason: "never" }];
    events[connection.id] = [event("client_registered", "other", 0, { by: ME }), event("token_deleted_admin", "ended", 0, { by: ME }), ...historyOf(connection)];
    return HttpResponse.json(clients[connection.id]);
  }),

  http.get(`${OAUTH}/calls/paths`, ({ params }) => {
    const shown = params.name === "shop";
    const list = marks[String(params.name)] ?? [];
    return HttpResponse.json({ items: shown ? PATHS.map((p) => ({ ...p, marked: list.some((m) => m.method === p.method && m.path === p.path) })) : [], more: false, marks: list });
  }),

  http.get(`${ADMIN}/connection-instances/api/:name/read-operations`, ({ params }) => HttpResponse.json({ operations: marks[String(params.name)] ?? [] })),
  http.post(`${ADMIN}/connection-instances/api/:name/read-operations`, async ({ params, request }) => {
    const op = (await request.json()) as { method: string; path: string };
    const name = String(params.name);
    const list = marks[name] ?? [];
    if (!list.some((m) => m.method === op.method && m.path === op.path)) marks[name] = [{ ...op, added_by: ME, added_at: ago(0), calls: 0, gone: false }, ...list];
    return HttpResponse.json({ operations: marks[name] }, { status: 201 });
  }),
  http.delete(`${ADMIN}/connection-instances/api/:name/read-operations`, ({ params, request }) => {
    const q = new URL(request.url).searchParams;
    const name = String(params.name);
    marks[name] = (marks[name] ?? []).filter((m) => m.method !== q.get("method") || m.path !== q.get("path"));
    return HttpResponse.json({ operations: marks[name] });
  }),

  http.post(`${ADMIN}/gateway/connections/:name/refresh`, ({ params }) => {
    const connection = findMockConnection("mcp", String(params.name));
    if (!connection) return problem(404, "there is no such connection");
    if (connection.answers === "no") return HttpResponse.json({ healthy: false, tools: [], error: "connection timed out after 10 seconds" }, { status: 503 });
    return HttpResponse.json({ healthy: true, tools: mockTools.filter((t) => t.connection === connection.name).map((t) => t.name), added: [], removed: [] });
  }),
];

