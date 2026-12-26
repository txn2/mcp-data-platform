import { http, HttpResponse } from "msw";

import type { Correction, InsightDetail } from "@/api/portal/hooks/insights";
import { mockFits } from "../data/inbox";
import { ago, changeInsight, LONG_TABLE, ME, mockInsight, mockInsights, mockRelatedPages, mockTableNow, tableOf, takeInsightBack } from "../data/insights";
import { mockList, mockPlace, type MockList } from "../serverList";
import { mockUndo } from "./shared";

// Insights and their review (#3338, #3339, internal/portal/insights).
// localStorage["mock-persona"] = "analyst" is somebody who only sees their own.

const PATH = "/api/v1/portal/knowledge/insights";

const refused = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });
const reviews = () => globalThis.localStorage?.getItem("mock-persona") !== "analyst";
const gone = () => refused(404, "This insight was withdrawn, or it belongs to someone else.");

const by = (key: (i: InsightDetail) => string) => (a: InsightDetail, b: InsightDetail) => key(a).localeCompare(key(b));

const list = (order: "oldest" | "newest"): MockList<InsightDetail> => ({
  text: (i) => [i.text, ...i.tables.map((t) => t.name)],
  times: { found: (i) => i.found_at },
  filters: {
    status: (i) => [i.status], kind: (i) => [i.kind], sure: (i) => [i.sure], table: (i) => i.tables.map((t) => t.reference),
    found_by: (i) => [i.found_by], reviewed_by: (i) => [i.reviewed_by], came_back: (i) => (i.came_back ? ["yes"] : []),
  },
  sorts: {
    name: by((i) => i.name), status: by((i) => i.status), kind: by((i) => i.kind), sure: by((i) => i.sure), found: by((i) => i.since),
    found_by: by((i) => i.found_by), reviewed_by: by((i) => i.reviewed_by ?? ""), table: by((i) => i.tables[0]?.name ?? ""),
  },
  order: order === "oldest" ? by((i) => i.since) : (a, b) => b.since.localeCompare(a.since),
  labels: { table: (v) => [...mockInsights().flatMap((i) => i.tables), LONG_TABLE].find((t) => t.reference === v)?.name ?? v },
});

function asked(request: Request) {
  const of = new URL(request.url).searchParams.get("of") ?? "mine";
  const all = mockInsights();
  if (of === "mine") return { of, items: all.filter((i) => i.found_by === ME), list: list("newest") };
  return of === "review" ? { of, items: all.filter((i) => i.status === "waiting"), list: list("oldest") } : { of, items: all, list: list("newest") };
}

function waiting() {
  const all = mockInsights().filter((i) => i.status === "waiting").map((i) => i.since).sort((a, b) => a.localeCompare(b));
  return { count: all.length, oldest_at: all[0], over_30_days: all.filter((at) => at < ago(30)).length };
}

/** What this person may see of one, and may do with it. */
function shown(id: string): InsightDetail | undefined {
  const one = mockInsight(id);
  if (!one || reviews()) return one;
  return one.found_by === ME ? { ...one, may: { ...one.may, approve: false, decline: false, outdate: false } } : undefined;
}

function stale(request: Request, one: InsightDetail) {
  const based = request.headers.get("If-Match")?.replace(/"/g, "");
  if (!based || based === one.version) return undefined;
  return refused(409, "this was changed since you opened it", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: one.found_by, changed_at: one.since });
}

const STATUS = { approve: "approved", decline: "declined", outdated: "outdated" } as const;
type Decision = { decision: keyof typeof STATUS; note?: string; replaced_by?: string };

const decided = (id: string, { decision, note, replaced_by }: Decision) =>
  changeInsight(id, {
    status: STATUS[decision], came_back: false, decision: { by: ME, at: new Date().toISOString(), note: note || undefined },
    replaced_by: replaced_by ? { reference: replaced_by, name: replaced_by.includes("insight") ? (mockInsight(replaced_by.slice("mcp:insight:".length))?.name ?? "") : "How we count a sale", kind: replaced_by.split(":")[1] } : undefined,
  });

const withUndo = (id: string, restore: () => void) => HttpResponse.json({ ...shown(id), undo: mockUndo(restore) });

/** The Dashboard counts by the words the records are stored with. */
const STORED = { waiting: "pending", approved: "approved", applied: "applied", declined: "rejected", outdated: "superseded" };

export const insightHandlers = [
  http.get(`${PATH}/list`, ({ request }) => {
    const { of, items, list: how } = asked(request);
    if (of !== "mine" && !reviews()) return refused(403, "your persona does not review insights");
    return mockList(request, items, how, of === "mine" ? {} : { waiting: waiting() });
  }),
  http.post(`${PATH}/bulk`, async ({ request }) => {
    const { action, ids, versions = {}, args } = (await request.json()) as { action: "approve" | "decline"; ids: string[]; versions?: Record<string, string>; args?: { reason?: string } };
    const newer = (id: string) => id in versions && versions[id] !== mockInsight(id)?.version;
    const can = ids.filter((id) => mockInsight(id)?.status === "waiting" && !newer(id));
    const restores = can.map((id) => decided(id, { decision: action, note: args?.reason }));
    const skipped = ids.filter((id) => !can.includes(id)).map((id) => ({ id, reason: !mockInsight(id) ? "not found or no access" : mockInsight(id)!.status === "waiting" ? "Dana Kim changed it since you read it." : "It is decided already." }));
    return HttpResponse.json({ action, requested: ids.length, applied: can, skipped, undo: mockUndo(() => [...restores].reverse().forEach((r) => r())) });
  }),
  http.get(`${PATH}/:id/place`, ({ params, request }) => {
    const { items, list: how } = asked(request);
    const place = mockPlace(request, items, how, String(params.id));
    return place.position ? HttpResponse.json(place) : gone();
  }),
  http.get(`${PATH}/:id/tables`, ({ params }) => {
    const one = shown(String(params.id));
    if (!one) return gone();
    const items = one.tables.map(mockTableNow);
    const different = one.text.startsWith("Forty-one") ? { table: tableOf("finance.store_costs"), said: 41, now: 19_680 } : undefined;
    return HttpResponse.json({ items, hidden: one.hidden_tables, different });
  }),
  http.get(`${PATH}/:id/pages`, ({ params }) => {
    const fits = mockFits[String(params.id)];
    if (fits) return HttpResponse.json({ items: fits });
    const one = shown(String(params.id));
    return one && reviews() ? HttpResponse.json({ items: mockRelatedPages(one) }) : gone();
  }),
  http.post(`${PATH}/:id/decision`, async ({ params, request }) => {
    const one = shown(String(params.id));
    if (!one) return gone();
    const sent = (await request.json()) as Decision;
    if (sent.decision === "decline" && !sent.note) return refused(400, "Say why. The person who found it reads this.");
    return stale(request, one) ?? withUndo(one.id, decided(one.id, sent));
  }),
  http.post(`${PATH}/:id/take-back`, ({ params }) => {
    const id = String(params.id);
    return shown(id)?.may.take_back ? HttpResponse.json({ id, undo: mockUndo(takeInsightBack(id)) }) : gone();
  }),
  http.put(`${PATH}/:id`, async ({ params, request }) => {
    const one = shown(String(params.id));
    if (!one?.may.correct) return gone();
    const { text, kind, tables } = (await request.json()) as Correction;
    const again = one.status === "declined";
    const named = mockInsights().flatMap((i) => i.tables);
    const change = { text, kind, tables: tables.map((ref) => named.find((t) => t.reference === ref) ?? { reference: ref, name: ref.split(".").pop()!.replace(")", "") }) };
    const restart = again ? { status: "waiting" as const, since: new Date().toISOString(), declined_before: one.decision, decision: undefined } : {};
    return stale(request, one) ?? withUndo(one.id, changeInsight(one.id, { ...change, ...restart }));
  }),
  http.get(`${PATH}/:id`, ({ params }) => {
    const one = shown(String(params.id));
    return one ? HttpResponse.json(one) : gone();
  }),
  // The numbers of the Dashboard, which every administrator may read.
  http.get("/api/v1/admin/knowledge/insights/stats", () => {
    const count = (of: (i: InsightDetail) => string) => mockInsights().reduce<Record<string, number>>((n, i) => ({ ...n, [of(i)]: (n[of(i)] ?? 0) + 1 }), {});
    const by_status = count((i) => STORED[i.status]);
    return HttpResponse.json({ total_pending: by_status["pending"] ?? 0, by_status, by_category: count((i) => i.kind), by_confidence: count((i) => i.sure), by_entity: [] });
  }),
];
