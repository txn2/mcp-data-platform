import { http, HttpResponse } from "msw";
import type { Asset } from "@/api/portal/types";
import type { FacetCount, SavedView, ViewFilters, ViewRun, ViewShare } from "@/api/portal/hooks/views";
import type { ViewQuestion, ViewRow } from "@/api/portal/hooks/viewList";
import { ME, liveAssets, ownerOf } from "../data/assetStore";
import { mockCollections } from "../data/collections";
import { mockList, type MockList } from "../serverList";
import { stale } from "./answers";

// Saved views (#2505) for the demo and the screenshots: three of the signed-in
// person's own views and two shared with them, run over the mock assets with
// the filters the server applies. Creating, changing, sharing and deleting
// change the lists for the life of the page.

const PORTAL_BASE = "/api/v1/portal";
const DAY = 24 * 60 * 60 * 1000;
const ago = (ms: number) => new Date(Date.now() - ms).toISOString();

function view(id: string, name: string, filters: ViewFilters, extra: Partial<SavedView> & { list?: ViewQuestion } = {}): SavedView {
  return {
    id,
    owner_email: ME,
    name,
    description: "",
    filters,
    sort: "updated_at:desc",
    layout: "grid",
    created_at: ago(30 * DAY),
    updated_at: ago(DAY),
    permission: "owner",
    ...extra,
  };
}

export const mockViews: SavedView[] = [
  view("view-001", "Sales work", { tags: ["sales"] }, {
    description: "Sales reports and dashboards, by how far along each is.",
    layout: "board_status",
    updated_at: ago(60 * 60 * 1000),
  }),
  view("view-002", "My drafts", { scope: "mine", status: "draft" }, { layout: "table", updated_at: ago(5 * DAY) }),
  view("view-003", "Reports by tag", { content_types: ["text/html"] }, { layout: "board_tag", updated_at: ago(12 * DAY) }),
  view("view-101", "Data quality checks", { tags: ["data-quality"] }, {
    owner_email: "lisa.chang@example.com",
    permission: "editor",
    layout: "board_tag",
    updated_at: ago(2 * DAY),
  }),
  view("view-102", "Quarterly pack", { q: "quarterly" }, {
    owner_email: "david.park@example.com",
    permission: "viewer",
    layout: "table",
    updated_at: ago(9 * DAY),
  }),
  view("view-103", "Regional numbers", {}, {
    owner_email: "priya.patel@example.com",
    permission: "viewer",
    layout: "table",
    updated_at: ago(20 * DAY),
    list: { q: "", filters: { tag: ["stores"], collection: ["view:view-103"] }, attributes: [], sort: "-updated" },
  }),
  view("view-104", "Web pages and drawings of last month, ready to use", {}, {
    description: "Look here before you ask for a new page.",
    layout: "grid",
    updated_at: ago(26 * DAY),
    list: { q: "", filters: { kind: ["web", "svg"], status: ["published"], updated: ["30d"] }, attributes: [], sort: "name" },
  }),
];

/** The view as a question to the list of assets. The first ones hold the older fields. */
function questionOf(v: SavedView & { list?: ViewQuestion }): ViewQuestion {
  const { filters: f } = v;
  const [key = "updated_at", dir] = v.sort.split(":");
  const old: ViewQuestion = {
    q: f.q ?? "",
    filters: { ...(f.scope && f.scope !== "all" && { scope: [f.scope] }), ...(f.tags?.length && { every_tag: f.tags }), ...(f.authors?.length && { owner: f.authors }), ...(f.status && { status: [f.status] }), ...(f.verified && { verified: ["yes"] }), ...(f.content_types?.length && { content_type: f.content_types }) },
    attributes: [],
    sort: `${dir === "desc" ? "-" : ""}${key.replace("_at", "")}`,
  };
  const list = v.list ?? old;
  const inside = list.filters.collection ?? [];
  const names = inside.flatMap((id) => mockCollections.filter((c) => c.id === id).map((c) => [id, c.name]));
  return { ...list, names: Object.fromEntries(names) as Record<string, string>, hidden_collections: v.id === "view-103" ? 1 : 0 };
}

const starred = new Set(["view-001"]);

/** Stars a view or takes the star off, for the favorites routes. */
export function starView(id: string, on: boolean) {
  if (on) starred.add(id);
  else starred.delete(id);
}

function rowOf(v: SavedView): ViewRow {
  const mine = v.permission === "owner";
  const has = shares.filter((s) => s.view_id === v.id);
  return { ...v, list: questionOf(v), mine, starred: starred.has(v.id), ...(mine && { shared_with: { people: has.filter((s) => s.shared_with_email).length, personas: has.filter((s) => s.shared_with_persona).length, everyone: has.some((s) => s.everyone) } }) };
}

const viewList: MockList<ViewRow> = {
  text: (v) => [v.name, v.description, v.owner_email],
  filters: { scope: (v) => [v.mine ? "mine" : "shared"], starred: (v) => (v.starred ? ["yes"] : []), owner: (v) => [v.owner_email], layout: (v) => [v.layout] },
  times: { updated: (v) => v.updated_at },
  sorts: { name: (a, b) => a.name.localeCompare(b.name), owner: (a, b) => a.owner_email.localeCompare(b.owner_email), updated: (a, b) => a.updated_at.localeCompare(b.updated_at), created: (a, b) => a.created_at.localeCompare(b.created_at) },
  order: (a, b) => b.updated_at.localeCompare(a.updated_at),
};

const mockShares: ViewShare[] = [
  { id: "vsh-1", view_id: "view-001", shared_with_persona: "analyst", permission: "viewer", created_at: ago(3 * DAY) },
  { id: "vsh-2", view_id: "view-003", shared_with_email: "emily.watson@example.com", permission: "editor", created_at: ago(2 * DAY) },
  { id: "vsh-3", view_id: "view-003", everyone: true, permission: "viewer", created_at: ago(DAY) },
];

let views: SavedView[] = [...mockViews];
let shares: ViewShare[] = [...mockShares];
let seq = 0;

/** Puts the views and shares back as the page opened them; tests start here. */
export function resetViewMocks(): void {
  views = [...mockViews];
  shares = [...mockShares];
  seq = 0;
}

function matches(a: Asset, f: ViewFilters): boolean {
  if (f.scope === "mine" && ownerOf(a) !== ME) return false;
  if (f.scope === "shared" && ownerOf(a) === ME) return false;
  if (f.q && !`${a.name} ${a.description ?? ""}`.toLowerCase().includes(f.q.toLowerCase())) return false;
  if (f.tags?.length && !f.tags.every((t) => a.tags.includes(t))) return false;
  if (f.authors?.length && !f.authors.includes(a.owner_email)) return false;
  if (f.status && (a.status?.value ?? "none") !== f.status) return false;
  if (f.verified && !a.verification) return false;
  if (f.content_types?.length && !f.content_types.includes(a.content_type)) return false;
  return true;
}

function count(values: string[]): FacetCount[] {
  const m = new Map<string, number>();
  for (const v of values) m.set(v, (m.get(v) ?? 0) + 1);
  return [...m.entries()].map(([value, n]) => ({ value, count: n })).sort((x, y) => y.count - x.count);
}

function run(v: SavedView, limit: number, offset: number): ViewRun {
  const all = liveAssets().filter((a) => matches(a, v.filters));
  return {
    view: v,
    data: all.slice(offset, offset + limit),
    total: all.length,
    limit,
    offset,
    groups: { statuses: count(all.map((a) => a.status?.value ?? "none")), tags: count(all.flatMap((a) => a.tags)) },
  };
}

const notFound = () => HttpResponse.json({ detail: "view not found" }, { status: 404 });
const find = (id: unknown) => views.find((v) => v.id === id);

export const viewHandlers = [
  http.get(`${PORTAL_BASE}/views`, () =>
    HttpResponse.json({
      views: views.map((v) => (v.permission === "owner" ? { ...v, shares: shares.filter((s) => s.view_id === v.id) } : v)),
    }),
  ),
  http.get(`${PORTAL_BASE}/views/list`, ({ request }) => mockList(request, views.map(rowOf), viewList)),
  http.post(`${PORTAL_BASE}/views`, async ({ request }) => {
    const body = (await request.json()) as Partial<ViewRow>;
    if (!body.name?.trim()) return HttpResponse.json({ detail: "enter a name for the view" }, { status: 400 });
    const v = view(`view-new-${++seq}`, body.name.trim(), body.filters ?? {}, {
      description: body.description ?? "",
      sort: body.sort || "updated_at:desc",
      layout: body.layout || "grid",
      ...(body.list && { list: body.list }),
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString(),
    });
    views = [v, ...views];
    return HttpResponse.json(rowOf(v), { status: 201 });
  }),
  http.get(`${PORTAL_BASE}/views/:id`, ({ params }) => {
    const v = find(params.id);
    return v ? HttpResponse.json(rowOf(v)) : notFound();
  }),
  http.patch(`${PORTAL_BASE}/views/:id`, async ({ params, request }) => {
    const v = find(params.id);
    if (!v) return notFound();
    if (v.permission === "viewer") return HttpResponse.json({ detail: "only editors can change this view" }, { status: 403 });
    const old = stale(request, v.updated_at, "lisa.chang@example.com");
    if (old) return old;
    const patch = (await request.json()) as Partial<ViewRow>;
    const next = { ...v, ...patch, id: v.id, permission: v.permission, updated_at: new Date().toISOString() };
    views = views.map((x) => (x.id === v.id ? next : x));
    return HttpResponse.json(rowOf(next));
  }),
  http.delete(`${PORTAL_BASE}/views/:id`, ({ params }) => {
    const v = find(params.id);
    if (!v) return notFound();
    if (v.permission !== "owner") return HttpResponse.json({ detail: "only the owner may delete a view" }, { status: 403 });
    views = views.filter((x) => x.id !== v.id);
    shares = shares.filter((s) => s.view_id !== v.id);
    return new HttpResponse(null, { status: 204 });
  }),
  http.get(`${PORTAL_BASE}/views/:id/run`, ({ params, request }) => {
    const v = find(params.id);
    if (!v) return notFound();
    const url = new URL(request.url);
    const limit = Math.min(Number(url.searchParams.get("limit") ?? 50) || 50, 200);
    const offset = Number(url.searchParams.get("offset") ?? 0) || 0;
    return HttpResponse.json(run(v, limit, offset));
  }),
  http.get(`${PORTAL_BASE}/views/:id/shares`, ({ params }) => {
    const v = find(params.id);
    if (!v) return notFound();
    if (v.permission !== "owner") return HttpResponse.json({ detail: "only the owner may list shares" }, { status: 403 });
    return HttpResponse.json({ shares: shares.filter((s) => s.view_id === v.id) });
  }),
  http.post(`${PORTAL_BASE}/views/:id/shares`, async ({ params, request }) => {
    const v = find(params.id);
    if (!v) return notFound();
    const body = (await request.json()) as Partial<ViewShare>;
    const same = (s: ViewShare) =>
      s.view_id === v.id &&
      ((body.everyone && s.everyone) ||
        (!!body.shared_with_persona && s.shared_with_persona === body.shared_with_persona) ||
        (!!body.shared_with_email && s.shared_with_email === body.shared_with_email));
    const share: ViewShare = {
      id: shares.find(same)?.id ?? `vsh-new-${++seq}`,
      view_id: v.id,
      shared_with_email: body.shared_with_email,
      shared_with_persona: body.shared_with_persona,
      everyone: body.everyone,
      permission: body.everyone ? "viewer" : body.permission === "editor" ? "editor" : "viewer",
      created_by: ME,
      created_at: new Date().toISOString(),
    };
    shares = [...shares.filter((s) => !same(s)), share];
    return HttpResponse.json(share, { status: 201 });
  }),
  http.delete(`${PORTAL_BASE}/views/:id/shares/:shareId`, ({ params }) => {
    shares = shares.filter((s) => !(s.view_id === params.id && s.id === params.shareId));
    return new HttpResponse(null, { status: 204 });
  }),
];

/** A view as a library entry, for the favorites and recents mocks. */
export function viewEntry(id: string): { name: string; owner_email: string; updated_at: string } | undefined {
  const v = views.find((x) => x.id === id);
  return v ? { name: v.name, owner_email: v.owner_email, updated_at: v.updated_at } : undefined;
}
