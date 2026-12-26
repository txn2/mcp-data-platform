import { http, HttpResponse } from "msw";

import type { Schema, Shapes, Values } from "@/api/apis/operations";
import { LEFT_OUT, mockCatalogOps, mockServices, mockShapes, type MockOp, type MockService } from "../data/operations";
import { mockList } from "../serverList";

// The operations of the connected services, and those that an API catalog
// describes, as an administrator sees them (#3424, #3425).

const APIS = "/api/v1/apis";
const CATALOGS = "/api/v1/admin/api-catalogs";
const CONNECTIONS = "/api/v1/admin/connections/:kind/:name";

const refused = (status: number, detail: string) => HttpResponse.json({ type: "about:blank", title: detail, status, detail }, { status });
const groupOf = (o: MockOp) => `${o.spec}|${o.topics[0] ?? ""}`;
const summaryOf = ({ operation_id, spec, method, path, summary, topics, reads, deprecated }: MockOp) => ({ operation_id, spec, method, path, summary, topics, reads, deprecated });
const serviceOf = ({ name, kind, description, url, listed, ops }: MockService) => ({ name, kind, description, url, listed, operations: ops.length });

/** The order the server lists operations in: by part and topic, what has none last. */
function byPlace(a: MockOp, b: MockOp): number {
  const topic = (o: MockOp) => o.topics[0] ?? "\uffff";
  return a.spec.localeCompare(b.spec) || topic(a).localeCompare(topic(b)) || a.path.localeCompare(b.path) || a.method.localeCompare(b.method);
}

type Source = Pick<MockService, "ops" | "more" | "unread"> & { connection?: object };

async function listOf(request: Request, { ops, more = false, unread = [], connection }: Source) {
  const url = new URL(request.url);
  const asked = mockList(request, ops, {
    text: (o) => [o.operation_id, o.path, o.summary, o.spec, o.method, o.description, ...o.topics],
    filters: { group: (o) => [groupOf(o)], do: (o) => [o.reads ? "read" : "change"], topic: (o) => o.topics },
    order: byPlace,
  });
  const answer = (await asked.clone().json()) as { items?: MockOp[]; filters: { group: { value: string; count: number }[] } };
  if (!answer.items) return asked;
  const inOrder = [...ops].sort(byPlace).map(groupOf);
  const groups = answer.filters.group.filter((g) => g.count > 0 && (!url.searchParams.get("f.group") || url.searchParams.get("f.group") === g.value));
  const reads = ops.filter((o) => o.reads).length;
  return HttpResponse.json({
    ...answer, connection, unread, reads, changes: ops.length - reads, more_not_allowed: more,
    items: answer.items.map(summaryOf),
    groups: groups.map((g) => ({ value: g.value, spec: g.value.split("|")[0], topic: g.value.split("|")[1], count: g.count })).sort((a, b) => inOrder.indexOf(a.value) - inOrder.indexOf(b.value)),
  });
}

function topicsOf(ops: MockOp[]) {
  const topics = new Map<string, MockOp[]>();
  for (const o of ops) for (const t of o.topics) topics.set(t, [...(topics.get(t) ?? []), o]);
  return HttpResponse.json({ topics: [...topics].map(([name, all]) => ({ name, count: all.length, operations: all.slice(0, 3).map(summaryOf) })).sort((a, b) => b.count - a.count || a.name.localeCompare(b.name)) });
}

/** The named shapes that a schema reaches. */
function reached(schemas: (Schema | undefined)[], from: Shapes): Shapes {
  const out: Shapes = {};
  const waits = [JSON.stringify(schemas)];
  while (waits.length > 0) {
    for (const [, name] of waits.pop()!.matchAll(/#\/shapes\/(\w+)/g)) {
      if (out[name!] || !from[name!]) continue;
      out[name!] = from[name!]!;
      waits.push(JSON.stringify(from[name!]));
    }
  }
  return out;
}

const findOp = (ops: MockOp[], id: unknown, request: Request) => {
  const spec = new URL(request.url).searchParams.get("spec");
  return ops.find((o) => o.operation_id === decodeURIComponent(String(id)) && (!spec || o.spec === spec));
};
const missing = () => refused(404, "there is no such operation, or you may not use it");

function detailOf(o: MockOp | undefined, more: object = {}) {
  if (!o) return missing();
  const { [LEFT_OUT]: _, ...shapes } = reached([...(o.parameters ?? []).map((p) => p.schema), o.body?.schema, ...(o.responses ?? []).map((r) => r.schema)], mockShapes);
  return HttpResponse.json({ kind: "rest", ...o, ...more, shapes });
}

function shapesOf(name: string) {
  const shape = mockShapes[name];
  return shape ? HttpResponse.json({ shapes: { [name]: shape, ...reached([shape], mockShapes) } }) : refused(404, "there is no such shape");
}

const service = (name: unknown) => mockServices.find((s) => s.name === name);
/** Every operation of a connection, for an administrator. */
const whole = (name: unknown) => service(name === "crm" || /^supplier/.test(String(name)) ? "customer-notes" : name);
const none = () => refused(404, "there is no such connection, or you may not use it");

/** What a service answers to a call from the portal. The number 404 is one that nothing has. */
function answerTo(o: MockOp, sent: Values) {
  const first = Object.values(sent.path_params ?? {})[0];
  if (first === "404") return { outcome: "answered", status: 404, took_ms: 84, body: { message: "not found" }, cut: false, bytes: 24 };
  if (first === "held") return { outcome: "held", took_ms: 12, approval_id: "req-201", cut: false, bytes: 0 };
  if (first === "refused") return { outcome: "refused", took_ms: 6, message: "Your persona does not allow this operation.", hint: "Contact an administrator for access.", cut: false, bytes: 0 };
  if (first === "failed") return { outcome: "failed", took_ms: 30_000, message: "The service did not respond within 30 seconds.", cut: false, bytes: 0 };
  if (o.method === "DELETE") return { outcome: "answered", status: 204, took_ms: 131, cut: false, bytes: 0 };
  const body = { id: first ?? "10482", state: "sent", created_at: "2026-12-21T09:14:00Z", lines: [{ product_id: "P-118", amount: 2, price: 19.9 }] };
  return { outcome: "answered", status: o.method === "POST" ? 201 : 200, took_ms: 212, body: o.kind === "graphql" ? { data: { [o.operation_id]: body } } : body, cut: false, bytes: 214 };
}

export const apiBrowseHandlers = [
  http.get(`${APIS}/list`, ({ request }) => mockList(request, mockServices.map(serviceOf), {
    text: (s) => [s.name, s.description, s.url],
    order: (a, b) => a.name.localeCompare(b.name),
  })),
  http.get(`${APIS}/:connection/operation-list`, ({ params, request }) => {
    const s = service(params.connection);
    return s ? listOf(request, { ...s, connection: serviceOf(s) }) : none();
  }),
  http.get(`${APIS}/:connection/topics`, ({ params }) => {
    const s = service(params.connection);
    return s ? topicsOf(s.ops) : none();
  }),
  http.get(`${APIS}/:connection/operations/:operation/detail`, ({ params, request }) => {
    const s = service(params.connection);
    if (!s) return none();
    const o = findOp(s.ops, params.operation, request);
    return detailOf(o, { saved: o?.saved ?? [] });
  }),
  http.get(`${APIS}/:connection/operations/:operation/shapes/:shape`, ({ params }) => shapesOf(String(params.shape))),
  http.post(`${APIS}/:connection/operations/:operation/try`, async ({ params, request }) => {
    const o = findOp(service(params.connection)?.ops ?? [], params.operation, request);
    return o ? HttpResponse.json(answerTo(o, (await request.json()) as Values)) : missing();
  }),

  http.get(`${CONNECTIONS}/operations/list`, ({ params, request }) => {
    const s = whole(params.name);
    return s ? listOf(request, { ...s, more: false, connection: serviceOf(s) }) : none();
  }),
  http.get(`${CONNECTIONS}/operations/topics`, ({ params }) => topicsOf(whole(params.name)?.ops ?? [])),
  http.get(`${CONNECTIONS}/operations/:operation/detail`, ({ params, request }) => detailOf(findOp(whole(params.name)?.ops ?? [], params.operation, request))),
  http.get(`${CONNECTIONS}/operations/:operation/shapes/:shape`, ({ params }) => shapesOf(String(params.shape))),

  http.get(`${CATALOGS}/:id/operations/list`, ({ params, request }) => listOf(request, mockCatalogOps(String(params.id)))),
  http.get(`${CATALOGS}/:id/operations/topics`, ({ params }) => topicsOf(mockCatalogOps(String(params.id)).ops)),
  http.get(`${CATALOGS}/:id/operations/:operation/detail`, ({ params, request }) => {
    const o = findOp(mockCatalogOps(String(params.id)).ops, params.operation, request);
    return detailOf(o && { ...o, saved: undefined });
  }),
  http.get(`${CATALOGS}/:id/operations/:operation/shapes/:shape`, ({ params }) => shapesOf(String(params.shape))),
];
