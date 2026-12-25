import { http, HttpResponse } from "msw";

import type { CallHandlerKind, ConnectionHandler, NotApplying, TestCall, TestOutcome, TestStep } from "@/api/admin/hooks/connectionHandlers";
import { connectionHandlerStore as store, mockAutomationChoices, mockRecentCalls } from "../data/connectionHandlerStore";
import { mockSays } from "../data/settingsStore";
import { problem } from "./connectionList";

// The handlers of a connection and trying a call on them (#3463, #3464). A
// request about a handler of another page goes on to the mocks of that page.

const ADMIN = "/api/v1/admin";
const PORTAL = "/api/v1/portal";
const ENTRY: Record<string, string> = { policy: "decide(call)", transform: "transform(call, result)", watch: "main()" };

const listOf = (connection: string) => HttpResponse.json({ connection, data: store.of(connection) });
const has = (words: string, ...texts: string[]) => texts.join(" ").toLowerCase().includes(words.toLowerCase());

type Body = Partial<ConnectionHandler> & { kind: CallHandlerKind; connection: string; approve?: boolean; version?: number };

/** What the code of each automation makes of a call. */
function decided(h: ConnectionHandler, call: TestCall): TestStep {
  const step = { id: h.handler, kind: h.kind, script: h.name, ms: h.stats?.p50_ms || 8 };
  if (!h.running_version) return { ...step, outcome: "error", error: "no version is approved" };
  if (h.cannot_run) return { ...step, outcome: "error", error: h.cannot_run };
  if (h.script_id === "conh-refunds") return { ...step, outcome: "require_approval", says: "This refund is over $500." };
  if (h.script_id === "conh-night") return Number(call.at?.slice(11, 13) ?? 12) >= 20 ? { ...step, outcome: "deny", says: "Nothing can be deleted between 8 PM and 6 AM." } : { ...step, outcome: "allow" };
  return { ...step, outcome: "allow" };
}

const idOf = (call: TestCall): string => {
  const { operation_id, method, path } = (call.arguments ?? {}) as Record<string, string | undefined>;
  if (operation_id) return operation_id;
  if (!path) return call.tool;
  return /^\/orders\/\w+$/.test(path) && method === "GET" ? "get_order" : `${method} ${path}`;
};

function whyNot(h: ConnectionHandler, operation: string, call: TestCall): Partial<NotApplying> | null {
  if (!h.enabled) return { why: "off" };
  if (h.operations?.length && !h.operations.includes(operation)) return { why: "operation" };
  if (h.users?.length && !h.users.includes(call.as_user ?? "") && !h.personas?.includes(call.as_persona ?? "")) return { why: "person" };
  const sent = (call.arguments ?? {}) as { path_params?: Record<string, unknown> };
  const odd = h.conditions.find((c) => sent.path_params?.[c.name] !== c.equals);
  return odd ? { why: "condition", condition: odd } : null;
}

const masked = (value: unknown): unknown => JSON.parse(JSON.stringify(value).replace(/\+?\d[\d ]{6,}(\d{4})"/g, '••• $1"')) as unknown;

function tried(connection: string, call: TestCall): TestOutcome {
  const operation = idOf(call);
  const all = store.of(connection).map((h) => ({ h, not: whyNot(h, operation, call) }));
  const on = all.filter((x) => !x.not).map((x) => x.h);
  const steps = on.filter((h) => h.kind === "policy").map((h) => decided(h, call));
  const base = { operation, persona: call.as_persona ?? "analyst", person_known: call.as_user ? call.as_user !== "nobody@example.com" : true, not_applying: all.flatMap(({ h, not }) => (not ? [{ id: h.handler, kind: h.kind, script: h.name, operations: h.operations, personas: h.personas, users: h.users, ...not }] : [])) };
  const denied = steps.find((s) => s.outcome === "deny" || (s.outcome === "error" && store.one(s.id)?.on_failure === "deny"));
  if (denied) return { ...base, outcome: "denied", handlers: steps, denied_by: denied.script, reason: denied.says ?? denied.error };
  if (steps.some((s) => s.outcome !== "allow")) return { ...base, outcome: "held", handlers: steps, approvers: ["administrators"], message: "The call would not be sent: it waits for an administrator." };
  const changing = on.filter((h) => h.kind === "transform");
  const watches = on.filter((h) => h.kind === "watch");
  const change = call.result === undefined ? [] : changing.map((h): TestStep => ({ id: h.handler, kind: "transform", script: h.name, ms: 11, outcome: h.cannot_run ? "error" : "transformed", ...(h.cannot_run && { error: h.cannot_run }) }));
  const broken = change.find((s) => s.outcome === "error");
  return {
    ...base, outcome: "runs", handlers: [...steps, ...change], transforms: changing.length, watches: watches.length, watched_by: watches.map((h) => ({ id: h.handler, script: h.name })),
    ...(call.result !== undefined && !broken && { result: masked(call.result) }), ...(broken && { transform_error: broken.error }),
  };
}

/** The refusal to approve a version when another one was saved since. `?mock=newer` saves one just before. */
function notNewest(script: string, { approve, version }: Body) {
  const known = mockAutomationChoices.find((a) => a.id === script)!;
  if (!approve || !version) return undefined;
  if (mockSays("newer") && !savedOnce) {
    savedOnce = true;
    store.saveVersion(script);
  }
  const latest = known.version;
  if (version === latest) return undefined;
  return problem(409, `${known.name} has version ${latest} now, and you looked at version ${version}. Look at version ${latest} first. Nothing was changed.`, {
    type: "urn:mcp-data-platform:problem:newer-version", version, latest_version: latest, changed_by: "david.park@example.com", changed_at: new Date(Date.now() - 120_000).toISOString(),
  });
}
let savedOnce = false;

const on = (id: string, enabled: boolean) => {
  const h = store.one(id);
  return h && HttpResponse.json(store.change(h, { enabled }));
};

export const connectionHandlerHandlers = [
  http.get(`${PORTAL}/connections/:connection/handlers`, ({ params }) => (store.of(String(params.connection)).length ? listOf(String(params.connection)) : undefined)),
  http.put(`${PORTAL}/connections/:connection/handlers/order`, async ({ params, request }) => {
    store.order(((await request.json()) as { ids: string[] }).ids);
    return listOf(String(params.connection));
  }),
  http.post(`${PORTAL}/connections/:connection/handlers/test`, async ({ params, request }) => {
    const call = (await request.json()) as TestCall;
    if (call.as_persona === "gone") return problem(400, "no persona is named “gone”");
    return HttpResponse.json(tried(String(params.connection), call));
  }),
  http.post(`${PORTAL}/scripts/:id/handlers`, async ({ params, request }) => {
    if (!mockAutomationChoices.some((a) => a.id === params.id)) return undefined;
    const body = (await request.json()) as Body;
    return notNewest(String(params.id), body) ?? HttpResponse.json(store.add(String(params.id), body), { status: 201 });
  }),
  http.put(`${PORTAL}/handlers/:id`, async ({ params, request }) => {
    const h = store.one(String(params.id));
    if (!h) return undefined;
    const body = (await request.json()) as Body;
    const based = request.headers.get("If-Match")?.replace(/"/g, "");
    if (based && based !== h.version) return problem(409, "this was changed since you opened it", { type: "urn:mcp-data-platform:problem:changed-since", version: based, latest_version: h.version, changed_by: "david.park@example.com", changed_at: new Date(Date.now() - 120_000).toISOString() });
    return notNewest(h.script_id, body) ?? HttpResponse.json(store.change(h, body));
  }),
  http.get(`${PORTAL}/scripts/:id/versions/:version`, ({ params, request }) => {
    if (!mockAutomationChoices.some((a) => a.id === params.id)) return undefined;
    const other = Number(new URL(request.url).searchParams.get("with"));
    const one = (version: number) => ({ version, source: store.code(version), saved_by: "david.park@example.com", saved_at: new Date(Date.now() - 120_000).toISOString() });
    return HttpResponse.json({ ...one(Number(params.version)), ...(other && { with: one(other) }) });
  }),
  http.delete(`${PORTAL}/handlers/:id`, ({ params }) => {
    const h = store.one(String(params.id));
    if (!h) return undefined;
    store.remove(h.handler);
    return HttpResponse.json({ handler: h.handler, deleted: true });
  }),
  http.post(`${PORTAL}/handlers/:id/enable`, ({ params }) => on(String(params.id), true)),
  http.post(`${PORTAL}/handlers/:id/disable`, ({ params }) => on(String(params.id), false)),
  http.get(`${PORTAL}/handlers/:id/failures`, ({ params }) => (store.one(String(params.id)) ? HttpResponse.json({ data: store.failures(String(params.id)) }) : undefined)),
  http.get(`${PORTAL}/handler-scripts`, ({ request }) => {
    const url = new URL(request.url);
    const [kind, q] = [url.searchParams.get("kind") ?? "policy", url.searchParams.get("q") ?? ""];
    const found = mockAutomationChoices.filter((a) => has(q, a.name, a.display_name ?? "", a.description ?? "", a.owner_email, ...(a.projects ?? [])));
    const fit = (a: (typeof found)[number]) => a.kinds.includes(kind as CallHandlerKind);
    const bare = (list: typeof found) => list.map(({ kinds: _kinds, ...a }) => a);
    return HttpResponse.json({ kind, entry: ENTRY[kind], scripts: bare(found.filter(fit)), others: bare(found.filter((a) => !fit(a))), more: false, looked: 41 });
  }),
  http.post(`${ADMIN}/connections/:kind/:name/calls/fit`, async ({ params, request }) => {
    const { operations, users, personas, conditions } = (await request.json()) as { operations: string[]; users: string[]; personas: string[]; conditions: unknown[] };
    const calls = operations.length ? operations.map((operation, i) => ({ operation, calls: /nothing/.test(operation) ? 0 : 86 + i * 128 })) : [{ operation: "get_order", calls: 1180 }, { operation: "list_orders", calls: 214 }];
    const narrowed = (users.length + personas.length ? 0.4 : 1) / (conditions.length ? 4 : 1);
    const fits = Math.round(calls.reduce((sum, c) => sum + c.calls, 0) * narrowed);
    return HttpResponse.json({ fits, people: fits ? 8 : 0, not_known: conditions.length ? 3 : 0, operations: fits ? calls : [], days: 7, calls_read: 5000, all_read: params.name !== "warehouse", since: new Date(Date.now() - 7 * 86_400_000).toISOString() });
  }),
  http.get(`${ADMIN}/connections/:kind/:name/calls/recent`, ({ params, request }) => {
    const q = new URL(request.url).searchParams.get("q") ?? "";
    const all = mockRecentCalls[String(params.name)] ?? [];
    const items = all.filter((c) => has(q, c.person, c.operation, c.line ?? "")).map(({ sent: _sent, ...c }) => c);
    return HttpResponse.json({ items, total: items.length, all: all.length, page: 1, per_page: 50, filters: {}, days: 7, calls_read: all.length, all_read: true, since: new Date(Date.now() - 7 * 86_400_000).toISOString() });
  }),
  http.get(`${ADMIN}/audit/events/:id/page`, ({ params }) => {
    const call = Object.values(mockRecentCalls).flat().find((c) => c.id === params.id);
    return call && HttpResponse.json({ id: call.id, at: call.at, person: call.person, tool: call.tool, connection: String(call.sent.connection ?? ""), result: "worked", title: call.tool, event: { id: call.id, ...(call.values_kept && { parameters: call.sent }) } });
  }),
];
