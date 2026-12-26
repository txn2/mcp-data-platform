import { http, HttpResponse } from "msw";

import type { AuditEvent } from "@/api/admin/types";
import { mockAuditEvents } from "../data/audit";
import { mockEvents, type MockEvent } from "../data/events";
import { mockList, mockPlace, type MockList } from "../serverList";

// The Dashboard's Events tab (#3439, internal/admin/eventsapi).

const EVENTS = "/api/v1/admin/audit/events";
const KEPT = 90;

const text = (key: keyof MockEvent) => (a: MockEvent, b: MockEvent) => String(a[key] ?? "").localeCompare(String(b[key] ?? ""));

const LIST: MockList<MockEvent> = {
  text: (e) => [e.person, e.tool, e.title, e.purpose, e.reason_name, e.connection, e.event.error_message],
  times: { at: (e) => e.at },
  filters: {
    st: (e) => [e.result], by: (e) => [e.person], tool: (e) => [e.tool], con: (e) => [e.connection], cat: (e) => (e.reason ? [e.reason] : []), src: (e) => [e.source], persona: (e) => [e.persona],
    kind: (e) => [e.kind], event: (e) => [e.event.event_kind], key: (e) => (e.api_key ? [e.api_key] : []), sess: (e) => [e.session], secret: () => [], handler: () => [],
  },
  sorts: { at: text("at"), by: text("person"), con: text("connection"), src: text("source_name"), persona: text("persona"), kind: text("kind_name"), tool: text("title"), ms: (a, b) => a.took_ms - b.took_ms },
  labels: {
    st: (v) => ({ worked: "Worked", failed: "Failed", waited: "Waited" })[v] ?? v,
    tool: (v) => mockEvents().find((e) => e.tool === v)?.title ?? v,
    cat: (v) => mockEvents().find((e) => e.reason === v)?.reason_name ?? v,
    src: (v) => mockEvents().find((e) => e.source === v)?.source_name ?? v,
    kind: (v) => mockEvents().find((e) => e.kind === v)?.kind_name ?? v,
  },
};

const rowOf = ({ event: _event, session_facts: _facts, approval_id: _request, ...row }: MockEvent) => row;

function answer(request: Request) {
  return mockList(request, mockEvents(), LIST, { kept_days: KEPT, capped: false });
}

async function file(request: Request) {
  const url = new URL(request.url);
  const json = url.searchParams.get("format") === "json";
  url.searchParams.delete("format");
  url.searchParams.set("per_page", "10000");
  const { items, total } = (await answer(new Request(url)).json()) as { items: MockEvent[]; total: number };
  const headers = { "X-Matching-Events": String(total), "X-Matching-Events-Capped": "false", "X-Saved-Events": String(items.length), "X-Oldest-Event": items[items.length - 1]?.at ?? "" };
  if (json) return HttpResponse.json({ events: items.map(rowOf), saved: items.length, matching: total }, { headers });
  const rows = items.map((e) => [e.at, e.person, e.tool, e.connection ?? ""].join(","));
  return new HttpResponse(["timestamp,user_id,tool_name,connection", ...rows].join("\n"), { headers: { ...headers, "Content-Type": "text/csv" } });
}

function sessionFacts({ session }: MockEvent) {
  const of = session ? mockEvents().filter((e) => e.session === session) : [];
  return of.length > 0 ? { id: session!, calls: of.length, started_at: of[of.length - 1]!.at } : undefined;
}

export const eventHandlers = [
  http.get(`${EVENTS}/list`, async ({ request }) => {
    const res = answer(request);
    if (!res.ok) return res;
    const body = (await res.json()) as { items: MockEvent[] };
    return HttpResponse.json({ ...body, items: body.items.map(rowOf) });
  }),
  // What the lists of calls and sessions offer in their filters.
  http.get(`${EVENTS}/filters`, () => {
    const each = (of: (e: AuditEvent) => string | undefined) => [...new Set(mockAuditEvents.map(of).filter((v): v is string => Boolean(v)))].sort();
    const user_labels = Object.fromEntries(mockAuditEvents.filter((e) => e.user_email).map((e) => [e.user_id, e.user_email]));
    return HttpResponse.json({ users: each((e) => e.user_id), tools: each((e) => e.tool_name), toolkit_kinds: each((e) => e.toolkit_kind), connections: each((e) => e.connection), sources: each((e) => e.source), user_labels });
  }),
  http.get(`${EVENTS}/list/export`, ({ request }) => file(request)),
  http.get(`${EVENTS}/:id/page`, ({ params, request }) => {
    const one = mockEvents().find((e) => e.id === params.id);
    if (!one) return HttpResponse.json({ type: "about:blank", title: "Not Found", status: 404, detail: "There is no event with this address." }, { status: 404 });
    return HttpResponse.json({ ...one, event: one.event satisfies AuditEvent, session_facts: sessionFacts(one), place: mockPlace(request, mockEvents(), LIST, one.id) });
  }),
];
