import { http, HttpResponse } from "msw";

import type { CollectionRow } from "@/api/portal/hooks/collectionList";
import type { Collection, CollectionSection } from "@/api/portal/types";
import { assetNamed, assetProjects, ME, PEOPLE, rowOf } from "../data/assetStore";
import { allCollections, closedInside, collectionFacts, collectionNamed, collectionOwner, collectionRow, itemsOf } from "../data/collectionStore";
import { mockList, mockPlace, type MockList } from "../serverList";
import { bulkAnswer, problem, stale } from "./answers";
import { mockUndo } from "./shared";

// Collections (#3360, #3361, #3362, #3450): the list, the page of one, its
// assets a page at a time, and what is changed in it.

const PORTAL = "/api/v1/portal";

const by = <T,>(of: (row: T) => string | number) => (a: T, b: T) => {
  const [x, y] = [of(a), of(b)];
  return typeof x === "number" ? x - (y as number) : x.localeCompare(String(y));
};

const collectionList: MockList<CollectionRow> = {
  text: (c) => [c.name, c.description],
  filters: {
    scope: (c) => [c.mine ? "mine" : "shared"],
    tag: (c) => c.tags,
    owner: (c) => [c.owner_email],
    owner_state: (c) => [c.owner_state],
    starred: (c) => (c.starred ? ["yes"] : []),
    assets: (c) => (c.assets === 0 ? ["none"] : []),
    project: (c) => (c.projects.length ? c.projects.map((p) => p.id) : ["none"]),
  },
  times: { created: (c) => c.created_at, updated: (c) => c.updated_at },
  sorts: { name: by((c) => c.name), owner: by((c) => c.owner_email), assets: by((c) => c.assets), updated: by((c) => c.updated_at), created: by((c) => c.created_at ?? "") },
  order: (a, b) => b.updated_at.localeCompare(a.updated_at),
  labels: {
    project: (v) => assetProjects.find((p) => p.id === v)?.name ?? "No project",
    owner_state: (v) => ({ left: "Owner is no longer active", key: "Created with an API key", person: "A person" })[v] ?? v,
    assets: () => "No assets",
  },
};

// An administrator is told for every collection whom it is shared with.
const NOBODY = { people: 0, personas: 0, signed_in: false, link: false };
const seen = (everyone = false) => allCollections.filter((c) => !c.deleted_at && (everyone || !collectionFacts(c).closed)).map(collectionRow).map((r) => (everyone && !r.shared ? { ...r, shared: NOBODY } : r));
const deny = () => globalThis.localStorage?.getItem("mock-persona") === "analyst";

/** Whether an administrator opens it as one, which gives every right: nobody shared it with them. */
const asAdmin = (c: Collection) => collectionFacts(c).closed && !deny();
const mayEdit = (c: Collection) => asAdmin(c) || collectionFacts(c).permission !== "viewer";

const MISSING = () => problem(404, "collection not found");

/** Who can open it, as far as the reader may know. */
function whoOf(c: Collection) {
  const { mine, shared } = collectionFacts(c);
  if (!mine) return { total: 0, counted: false, named: false, people: [], personas: [], everyone: false, link: false };
  const people = [{ email: collectionOwner(c), why: ["Owner"], owner: true }, ...PEOPLE.slice(0, shared?.people ?? 0).map((email) => ({ email, why: ["Shared with them"] }))];
  return { total: people.length, counted: true, named: true, people, personas: [], everyone: shared?.signed_in ?? false, link: shared?.link ?? false };
}

function pageOf(c: Collection) {
  const { mine } = collectionFacts(c);
  return {
    id: c.id, name: c.name, description: c.description, config: c.config, owner_id: c.owner_id, owner_email: collectionOwner(c), created_at: c.created_at, updated_at: c.updated_at,
    updated_by: mine ? ME : c.owner_email,
    ...(mine ? {} : { shared_by: c.owner_email }),
    sections: c.sections.map((s) => ({ id: s.id, title: s.title, description: s.description, assets: s.items.length })),
    assets: itemsOf(c).length,
    mine,
    can_edit: mayEdit(c),
    can_manage: mine || asAdmin(c),
    who: whoOf(c),
  };
}

/** The assets in the order of the collection, a page of them. */
function placed(c: Collection, asked: URLSearchParams) {
  const words = (asked.get("q") ?? "").toLowerCase();
  const section = asked.get("section");
  const all = c.sections.filter((s) => !section || s.id === section).flatMap((s) => s.items).map((i) => {
    const asset = closedInside(i.asset_id) ? undefined : assetNamed(i.asset_id);
    return { id: i.id, section_id: i.section_id, position: i.position, asset_id: i.asset_id, ...(asset && { asset: rowOf(asset) }) };
  }).filter((i) => !words || `${i.asset?.name ?? ""} ${i.asset?.description ?? ""}`.toLowerCase().includes(words));
  const page = Number(asked.get("page") ?? 1);
  const per = Number(asked.get("per_page") ?? 100);
  return { items: all.slice((page - 1) * per, page * per), total: all.length, page, per_page: per };
}

interface Sent {
  name?: string;
  description?: string;
  config?: Collection["config"];
  asset_id?: string;
  sections?: { title: string; description?: string; items?: { asset_id: string }[] }[];
}

let made = 0;

const sectionsOf = (id: string, sent: NonNullable<Sent["sections"]>): CollectionSection[] =>
  sent.map((s, i) => {
    const section = `${id}-n${++made}`;
    return { id: section, collection_id: id, title: s.title, description: s.description ?? "", position: i, created_at: new Date().toISOString(), items: (s.items ?? []).map((x, at) => ({ id: `${section}-i${at}`, section_id: section, asset_id: x.asset_id, position: at, created_at: new Date().toISOString() })) };
  });

const whole = (c: Collection) => {
  const { mine } = collectionFacts(c);
  return { ...c, owner_email: collectionOwner(c), is_owner: mine, can_edit: mayEdit(c), can_manage: mine || asAdmin(c) };
};

/** Changes a collection the caller may change, unless somebody else saved it since. */
async function change(request: Request, id: string, does: (c: Collection, sent: Sent) => void) {
  const c = collectionNamed(id);
  if (!c) return MISSING();
  if (!mayEdit(c)) return problem(403, "you do not have permission to edit this collection");
  const old = stale(request, c.updated_at, PEOPLE[0]!);
  if (old) return old;
  does(c, (await request.json()) as Sent);
  c.updated_at = new Date().toISOString();
  return HttpResponse.json(whole(c));
}

function make({ name = "", description = "", asset_id, sections }: Sent) {
  if (!name.trim()) return problem(400, "name is required");
  const id = `col-new-${++made}`;
  const now = new Date().toISOString();
  const c: Collection = { id, owner_id: "user-sarah", owner_email: ME, name: name.trim(), description, config: {}, created_at: now, updated_at: now, sections: sectionsOf(id, sections ?? (asset_id ? [{ title: "Assets", items: [{ asset_id }] }] : [])) };
  allCollections.unshift(c);
  return HttpResponse.json(whole(c), { status: 201 });
}

function addItem(c: Collection, { asset_id = "", section_id }: { asset_id?: string; section_id?: string }) {
  if (c.sections.length === 0) c.sections = sectionsOf(c.id, [{ title: "Assets" }]);
  const section = section_id ? c.sections.find((s) => s.id === section_id) : c.sections[c.sections.length - 1];
  if (!section) return problem(409, "section not found in this collection");
  if (section.items.some((i) => i.asset_id === asset_id)) return problem(409, "the asset is already in this section");
  const item = { id: `item-new-${++made}`, section_id: section.id, asset_id, position: section.items.length, created_at: new Date().toISOString() };
  section.items.push(item);
  return HttpResponse.json({ item, section_id: section.id, section_title: section.title }, { status: 201 });
}

interface SentBulk {
  action: string;
  ids: string[];
  args?: { shares?: { shared_with_email?: string }[]; project_ids?: string[] };
}

async function doBulk(request: Request) {
  const sent = (await request.json()) as SentBulk;
  const before = sent.ids.flatMap((id) => collectionNamed(id) ?? []).map((c) => ({ c, facts: structuredClone(collectionFacts(c)) }));
  const res = bulkAnswer(sent, (id) => {
    const c = collectionNamed(id);
    if (!c) return "not found or no access";
    const f = collectionFacts(c);
    if (!f.mine && deny()) return "only the owner can do this";
    if (sent.action === "trash") c.deleted_at = new Date().toISOString();
    if (sent.action === "share") f.shared = { ...f.shared!, people: (f.shared?.people ?? 0) + (sent.args?.shares ?? []).length, person: undefined };
    if (sent.action === "add_to_project") f.projects = assetProjects.filter((p) => sent.args?.project_ids?.includes(p.id) || f.projects.some((x) => x.id === p.id));
    return undefined;
  });
  if (sent.action === "trash") return res;
  const body = (await res.json()) as object;
  return HttpResponse.json({ ...body, undo: mockUndo(() => before.forEach(({ c, facts }) => Object.assign(collectionFacts(c), facts))) });
}

const has = (id: unknown, answer: (c: Collection) => Response) => {
  const c = collectionNamed(String(id));
  return c ? answer(c) : MISSING();
};

export const collectionListHandlers = [
  http.get(`${PORTAL}/collections/list`, ({ request }) => {
    const everyone = new URL(request.url).searchParams.get("everyone") === "true";
    if (everyone && deny()) return problem(403, "this list is for administrators");
    return mockList(request, seen(everyone), collectionList, { removed_filters: [] });
  }),
  http.post(`${PORTAL}/collections/bulk`, ({ request }) => doBulk(request)),
  http.get(`${PORTAL}/collections/:id/page`, ({ params }) => has(params.id, (c) => HttpResponse.json(pageOf(c)))),
  http.get(`${PORTAL}/collections/:id/place`, ({ request, params }) => HttpResponse.json(mockPlace(request, seen(), collectionList, String(params.id)))),
  http.get(`${PORTAL}/collections/:id/who-can-open`, ({ params }) => has(params.id, (c) => HttpResponse.json(whoOf(c)))),
  http.get(`${PORTAL}/collections/:id/assets/list`, ({ request, params }) => has(params.id, (c) => HttpResponse.json(placed(c, new URL(request.url).searchParams)))),
  http.delete(`${PORTAL}/collections/:id/items/:item`, ({ params }) => has(params.id, (c) => {
    c.sections.forEach((s) => { s.items = s.items.filter((i) => i.id !== params.item); });
    c.updated_at = new Date().toISOString();
    return HttpResponse.json(whole(c));
  })),
  http.post(`${PORTAL}/collections/:id/items`, async ({ request, params }) => {
    const sent = (await request.json()) as { asset_id: string; section_id?: string };
    return has(params.id, (c) => addItem(c, sent));
  }),
  http.post(`${PORTAL}/collections`, async ({ request }) => make((await request.json()) as Sent)),
  http.put(`${PORTAL}/collections/:id`, ({ request, params }) => change(request, String(params.id), (c, { name, description, config, sections }) => {
    Object.assign(c, { ...(name !== undefined && { name }), ...(description !== undefined && { description }), ...(config && { config: { ...c.config, ...config } }), ...(sections && { sections: sectionsOf(c.id, sections) }) });
  })),
  http.put(`${PORTAL}/collections/:id/sections`, ({ request, params }) => change(request, String(params.id), (c, { sections = [] }) => { c.sections = sectionsOf(c.id, sections); })),
  http.put(`${PORTAL}/collections/:id/config`, ({ request, params }) => change(request, String(params.id), (c, sent) => { c.config = { ...c.config, ...(sent as Collection["config"]) }; })),
  http.delete(`${PORTAL}/collections/:id`, ({ params }) => has(params.id, (c) => {
    c.deleted_at = new Date().toISOString();
    return new HttpResponse(null, { status: 204 });
  })),
];
