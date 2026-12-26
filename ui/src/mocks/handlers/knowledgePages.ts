import { http, HttpResponse } from "msw";

import type { KnowledgePageRow, TrashedPage } from "@/api/portal/hooks/pages";
import type { KnowledgePage } from "@/api/portal/types";
import { holding } from "../data/attributeStore";
import { mockInsights } from "../data/insights";
import { mockPageRefs, resolvePageRef } from "../data/knowledgePages";
import { mockWeb, reached, stepsFrom, wayBetween } from "../data/knowledgeWeb";
import { addPage, alikeTo, confirmMockPage, everyPage, factsOf, livePages, pageAt, pagesNaming, purgeAt, refsOf, rowOf, versionsOf, writePage } from "../data/pages";
import { mockFound, mockList, mockPlace, type MockList } from "../serverList";
import { mockUndo } from "./shared";

// The knowledge pages (#3334 to #3337, pkg/portal and internal/portal/pages).
// localStorage["mock-persona"] = "analyst" is somebody who only reads them.

const PATH = "/api/v1/portal/knowledge-pages";
const DAY = 86_400_000;

const refused = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });
const writes = () => globalThis.localStorage?.getItem("mock-persona") !== "analyst";
const gone = () => refused(404, "There is no page at this address.");
const by = <T,>(key: (row: T) => string) => (a: T, b: T) => key(a).localeCompare(key(b));

const fromLabel = (v: string) => (v.startsWith("vendor:") ? (everyPage().find((p) => p.vendor_catalog === v.slice(7))?.vendor ?? v) : "");

const PAGES: MockList<KnowledgePageRow & { body: string }> = {
  text: (p) => [p.title, p.summary, ...p.tags, p.body],
  filters: {
    tag: (p) => p.tags, from: (p) => [p.from], project: (p) => (p.projects.length ? p.projects.map((x) => x.id) : ["none"]),
    open_feedback: (p) => (p.open_feedback ? ["yes"] : []), changed_by: (p) => [p.updated_by || "portal"],
  },
  times: { updated: (p) => p.updated_at },
  sorts: { title: by((p) => p.title), updated: by((p) => p.updated_at), open_feedback: (a, b) => a.open_feedback - b.open_feedback, from: by((p) => p.from), changed_by: by((p) => p.updated_by) },
  order: (a, b) => b.updated_at.localeCompare(a.updated_at),
  labels: { from: fromLabel, project: (v) => livePages().flatMap((p) => rowOf(p).projects).find((x) => x.id === v)?.name ?? "" },
};

const TRASH: MockList<TrashedPage> = {
  text: (p) => [p.title],
  filters: { state: (p) => [p.hidden ? "hidden" : "trash"], from: (p) => [p.from] },
  times: { deleted: (p) => p.deleted_at },
  sorts: { title: by((p) => p.title), deleted: by((p) => p.deleted_at), from: by((p) => p.from) },
  order: (a, b) => b.deleted_at.localeCompare(a.deleted_at),
  labels: { from: fromLabel },
};

/** The rows of the list, without the ones that an attribute in the request leaves out. */
function asked(request: Request) {
  const params = new URL(request.url).searchParams;
  const found = params.getAll("attr").map((term) => holding(term));
  const removed = found.some((h) => typeof h === "string") ? ["attr"] : undefined;
  const sets = found.flatMap((h) => (typeof h === "string" ? [] : [new Set(h.filter((x) => x.kind === "knowledge_page").map((x) => x.id))]));
  const rows = livePages().filter((p) => sets.every((ids) => ids.has(p.id))).map((p) => ({ ...rowOf(p, params.get("q") ?? ""), body: p.body }));
  return { rows, removed };
}

const trashed = (): TrashedPage[] => everyPage().filter((p) => p.deleted_at).map((p) => {
  const f = factsOf(p, true);
  return { id: p.id, title: p.title, hidden: f.state === "hidden", from: f.from, vendor: p.vendor, updated_by: p.updated_by ?? "", deleted_at: p.deleted_at!, purge_at: f.purge_at, days_left: f.purge_at ? Math.max(0, Math.round((Date.parse(purgeAt(p)) - Date.now()) / DAY)) : undefined, may_restore: true };
});

function stale(request: Request, p: KnowledgePage) {
  const based = request.headers.get("If-Match")?.replace(/"/g, "");
  if (!based || based === String(p.current_version)) return undefined;
  return refused(409, "this was changed since you opened it", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: p.updated_by, changed_at: p.updated_at });
}

type Sent = Pick<KnowledgePage, "title" | "summary" | "body" | "tags"> & { force_new?: boolean };

/** `answer` for a page that is there, and a refusal where this person may not change it. */
const onPage = (answer: (p: KnowledgePage, request: Request) => Response | Promise<Response>, change = false) => ({ params, request }: { params: Record<string, string | readonly string[] | undefined>; request: Request }) => {
  const p = pageAt(String(params.id));
  if (!p) return gone();
  if (change && !writes()) return refused(403, "your persona only reads knowledge pages");
  return answer(p, request);
};

const answerWeb = (keep: (ref: string) => boolean, more: object = {}, step?: Map<string, number>) => {
  const { nodes, edges } = mockWeb();
  const kept = [...nodes.values()].filter((n) => keep(n.ref)).map((n) => ({ ...n, step: step?.get(n.ref) }));
  return HttpResponse.json({ nodes: kept, edges: edges.filter((e) => keep(e.from) && keep(e.to)), cut: false, ...more });
};

const graph = [
  http.get(`${PATH}/graph/around`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const web = mockWeb();
    const ref = q.get("ref") ?? "";
    if (!web.nodes.has(ref)) return refused(404, "There is no such item.");
    const steps = stepsFrom(web, ref, Number(q.get("steps") ?? 1));
    return answerWeb((r) => steps.has(r), {}, steps);
  }),
  http.get(`${PATH}/graph/everything`, ({ request }) => {
    const tag = new URL(request.url).searchParams.get("tag") ?? "";
    const { nodes, edges } = mockWeb();
    const pages = [...nodes.values()].filter((n) => n.kind === "knowledge_page" && (!tag || n.tags?.includes(tag))).map((n) => n.ref);
    const linked = new Set(edges.filter((e) => pages.includes(e.from) || pages.includes(e.to)).flatMap((e) => [e.from, e.to]));
    const shown = new Set(tag ? [...pages, ...linked] : nodes.keys());
    return answerWeb((r) => shown.has(r), { pages: pages.length, alone: pages.filter((p) => !linked.has(p)).length, deleted: [...shown].filter((r) => nodes.get(r)?.state === "deleted").length });
  }),
  http.get(`${PATH}/graph/way`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const web = mockWeb();
    const way = wayBetween(web, q.get("from") ?? "", q.get("to") ?? "");
    if (!way) return HttpResponse.json({ found: false, nodes: [], edges: [], cut: false });
    const steps = way.map((ref, i) => web.edges.find((e) => (e.from === ref && e.to === way[i + 1]) || (e.to === ref && e.from === way[i + 1]))).filter(Boolean);
    return HttpResponse.json({ found: true, nodes: way.map((ref) => web.nodes.get(ref)), edges: steps, cut: false });
  }),
  http.get(`${PATH}/graph/reach`, ({ request }) => {
    const ref = new URL(request.url).searchParams.get("ref") ?? "";
    const web = mockWeb();
    return HttpResponse.json({ before: reached(web, ref, "before"), after: reached(web, ref, "after"), more: false });
  }),
  http.get(`${PATH}/graph/find`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const words = (q.get("q") ?? "").toLowerCase();
    const found = [...mockWeb().nodes.values()].filter((n) => n.name.toLowerCase().includes(words) && (!q.get("kind") || n.kind === q.get("kind")));
    const many = new Map<string, number>();
    const items = found.filter((n) => many.set(n.kind, (many.get(n.kind) ?? 0) + 1).get(n.kind)! <= 8).map(({ ref, kind, name }) => ({ ref, kind, name, where: kind === "dataset" ? "acme-warehouse" : undefined }));
    return HttpResponse.json({ items });
  }),
];

export const knowledgePageHandlers = [
  ...graph,
  http.get(`${PATH}/list`, ({ request }) => {
    const { rows, removed } = asked(request);
    const hidden = everyPage().filter((p) => p.deleted_at && p.builtin).length;
    return mockList(request, rows, PAGES, { removed_filters: removed, ...(writes() && { hidden_builtin: hidden }) });
  }),
  http.get(`${PATH}/trash/list`, ({ request }) => (writes() ? mockList(request, trashed(), TRASH, { retention_days: 30 }) : refused(403, "your persona only reads knowledge pages"))),
  http.get(`${PATH}/similar`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    return HttpResponse.json({ pages: alikeTo(q.get("title") ?? "", q.get("except") ?? "").map(({ id, title, summary, updated_by, updated_at }) => ({ id, title, summary, updated_by, updated_at })) });
  }),
  http.get(`${PATH}/backlinks`, ({ request }) => HttpResponse.json({ pages: pagesNaming(new URL(request.url).searchParams.get("urn") ?? "") })),
  http.post(`${PATH}/refs/resolve`, async ({ request }) => {
    const { urns = [] } = (await request.json()) as { urns?: string[] };
    return HttpResponse.json({ refs: urns.map((urn) => ({ ...resolvePageRef(urn, "manual"), exists: urn !== "mcp:asset:ast-gone", accessible: true })) });
  }),
  http.post(`${PATH}/restore-builtin`, () => {
    const hidden = everyPage().filter((p) => p.deleted_at && p.builtin && !p.vendor_catalog);
    hidden.forEach((p) => delete p.deleted_at);
    return HttpResponse.json({ restored: hidden.length });
  }),
  http.get(`${PATH}/search`, ({ request }) => HttpResponse.json(mockFound(request, livePages(), (p) => [p.title, p.summary, ...p.tags]).map((page, i) => ({ page, score: 1 - i * 0.05 })))),
  http.get(PATH, ({ request }) => {
    const q = new URL(request.url).searchParams.get("q")?.toLowerCase() ?? "";
    const pages = livePages().filter((p) => p.title.toLowerCase().includes(q));
    return HttpResponse.json({ pages, total: pages.length });
  }),
  http.post(PATH, async ({ request }) => {
    if (!writes()) return refused(403, "your persona only reads knowledge pages");
    const sent = (await request.json()) as Sent;
    const alike = sent.force_new ? [] : alikeTo(sent.title);
    if (alike.length) return HttpResponse.json({ duplicate_blocked: true, message: "pages like this one exist", candidates: alike.map((p) => ({ id: p.id, slug: p.slug, title: p.title, score: 0.91, builtin: p.builtin ?? false, updated_by: p.builtin ? undefined : p.updated_by || p.created_by, updated_at: p.updated_at, can_open: true, can_change: !p.builtin && !p.project_id })) }, { status: 409 });
    return HttpResponse.json(addPage(sent), { status: 201 });
  }),
  http.get(`${PATH}/:id/place`, ({ params, request }) => {
    const { rows } = asked(request);
    const place = mockPlace(request, rows, PAGES, String(params.id));
    return place.position ? HttpResponse.json(place) : gone();
  }),
  http.get(`${PATH}/:id/facts`, ({ params }) => {
    if (params.id === "kp-closed") return HttpResponse.json({ state: "closed", from: "vendor:northwind", vendor: "Northwind" });
    const p = pageAt(String(params.id));
    return p && (writes() || !p.deleted_at) ? HttpResponse.json(factsOf(p, writes())) : gone();
  }),
  http.get(`${PATH}/:id/versions/list`, onPage((p, request) => {
    const offset = Number(new URL(request.url).searchParams.get("offset") ?? 0);
    const all = versionsOf(p).map(({ version, title, change_summary, created_by, created_at, by_agent, current }) => ({ version, title, change_summary, created_by, created_at, by_agent, current }));
    return HttpResponse.json({ versions: all.slice(offset, offset + 50), total: all.length });
  })),
  http.get(`${PATH}/:id/versions/:version`, ({ params }) => {
    const p = pageAt(String(params.id));
    const one = p && versionsOf(p).find((v) => v.version === Number(params.version));
    return one ? HttpResponse.json(one) : gone();
  }),
  http.post(`${PATH}/:id/confirm`, onPage((p, request) => {
    const other = stale(request, p);
    if (other) return other;
    const undo = mockUndo(confirmMockPage(p.id));
    return HttpResponse.json({ page: factsOf(p, true), undo });
  }, true)),
  http.post(`${PATH}/:id/restore`, onPage((p) => {
    delete p.deleted_at;
    return HttpResponse.json({ page: factsOf(p, true) });
  }, true)),
  http.get(`${PATH}/:id/refs`, onPage((p) => HttpResponse.json({ refs: refsOf(p) }))),
  http.post(`${PATH}/:id/refs`, onPage(async (p, request) => {
    const { add = [], remove = [] } = (await request.json()) as { add?: string[]; remove?: string[] };
    const now = mockPageRefs[p.id] ?? [];
    mockPageRefs[p.id] = [...now.filter((r) => !remove.includes(r)), ...add.filter((r) => !now.includes(r))];
    return HttpResponse.json({ add: add.filter((r) => !now.includes(r)), remove: remove.filter((r) => now.includes(r)) });
  }, true)),
  http.get(`${PATH}/:id/lineage`, onPage((p) => {
    const insights = p.id === "kp-returns" ? mockInsights().filter((i) => i.status === "applied") : [];
    return HttpResponse.json({ insights: insights.map((i) => ({ id: i.id, text: i.text, category: i.kind, status: i.status, confidence: i.sure, captured_by: i.found_by })), changesets: [] });
  })),
  http.get(`${PATH}/:id`, onPage((p) => (p.deleted_at ? gone() : HttpResponse.json(p)))),
  http.put(`${PATH}/:id`, onPage(async (p, request) => {
    if (p.builtin) return refused(403, "this page comes with the portal, and cannot be changed");
    const { title, summary, body, tags } = (await request.json()) as Sent;
    return stale(request, p) ?? HttpResponse.json(writePage(p, { title, summary, body, tags }));
  }, true)),
  http.delete(`${PATH}/:id`, onPage((p) => {
    Object.assign(p, { deleted_at: new Date().toISOString() });
    return new HttpResponse(null, { status: 204 });
  }, true)),
];

