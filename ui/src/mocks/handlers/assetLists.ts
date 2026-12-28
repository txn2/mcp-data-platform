import { http, HttpResponse } from "msw";

import type { AssetStatusValue } from "@/api/portal/types";
import { allAssets, ago, assetNamed, assetProjects, factsFor, liveAssets, ME, ownerOf, PEOPLE, rowOf, type AssetListRow } from "../data/assetStore";
import { changeItem, holding, valueText, groupViews } from "../data/attributeStore";
import { mockCollections } from "../data/collections";
import { mockFound, mockList, mockPlace, type MockList } from "../serverList";
import { problem } from "./answers";
import { mockUndo } from "./shared";

// The lists of assets (#3354, #3355, #3449) and what is done with many at once.

const PORTAL = "/api/v1/portal";
const DAY = 86_400_000;

for (const [i, a] of allAssets.entries()) {
  if (i % 5 === 1) changeItem("asset", a.id, { attributes: { "client-deliverable": { "billing-code": i % 2 ? "ACME-2041" : "ACME-2042", delivered: `2026-12-${String(1 + (i % 28)).padStart(2, "0")}` } } });
}

const attributesOf = (id: string): AssetListRow["attributes"] =>
  groupViews("asset", id).flatMap((g) => g.attributes.map((a) => ({ filter: `attr.${g.key}.${a.key}`, label: a.label, values: a.values.map((v) => v.text ?? (v.id && valueText(v.id)) ?? "") })));

const by = <T,>(of: (row: T) => string | number) => (a: T, b: T) => {
  const [x, y] = [of(a), of(b)];
  return typeof x === "number" ? x - (y as number) : x.localeCompare(String(y));
};

function accessOf(a: AssetListRow): string[] {
  if (!a.mine) return ["shared_with_you"];
  const { people = 0, personas = 0, signed_in, link } = a.shared ?? {};
  const has = [people > 0 && "people", personas > 0 && "persona", signed_in && "signed_in", link && "link"].filter((v): v is string => Boolean(v));
  return has.length ? has : ["owner"];
}

function unopened(a: AssetListRow): string[] {
  if (!a.last_opened) return ["30d", "90d", "180d", "never"];
  const days = (Date.now() - new Date(a.last_opened).getTime()) / DAY;
  return [days > 30 && "30d", days > 90 && "90d", days > 180 && "180d"].filter((v): v is string => Boolean(v));
}

const ACCESS: Record<string, string> = { owner: "Only the owner", people: "People", persona: "A persona", signed_in: "Everyone signed in", link: "Anyone with the link", shared_with_you: "Shared with you" };
const STATUS: Record<string, string> = { draft: "Draft", published: "Published", deprecated: "Outdated", none: "No status" };
const UNOPENED: Record<string, string> = { "30d": "Not opened for 30 days", "90d": "Not opened for 90 days", "180d": "Not opened for 180 days", never: "Never opened" };
const OWNERS: Record<string, string> = { left: "Owner is no longer active", key: "Created with an API key", person: "A person" };

export const assetList: MockList<AssetListRow> = {
  text: (a) => [a.name, a.description, ...(a.tags ?? [])],
  filters: {
    scope: (a) => [a.mine ? "mine" : "shared"],
    kind: (a) => [a.kind],
    content_type: (a) => [a.content_type],
    tag: (a) => a.tags ?? [],
    every_tag: (a) => a.tags ?? [],
    owner: (a) => [a.owner_email],
    owner_state: (a) => [a.owner_state],
    status: (a) => [a.status?.value ?? "none"],
    verified: (a) => (a.verification ? ["yes"] : []),
    starred: (a) => (a.starred ? ["yes"] : []),
    incomplete: (a) => (a.incomplete ? ["yes"] : []),
    collection: (a) => (a.collections ?? []).map((c) => c.id),
    project: (a) => (a.projects.length ? a.projects.flatMap((p) => [p.id, `only:${p.id}`]) : ["none"]),
    access: accessOf,
    connection: () => [],
    source: () => [],
    unopened,
  },
  times: { created: (a) => a.created_at, updated: (a) => a.updated_at },
  sorts: {
    name: by((a) => a.name),
    kind: by((a) => a.kind_label),
    owner: by((a) => a.owner_email),
    status: by((a) => a.status?.value ?? ""),
    updated: by((a) => a.updated_at),
    created: by((a) => a.created_at),
    size: by((a) => a.size_bytes),
    opens: by((a) => a.opens),
    last_opened: by((a) => a.last_opened ?? ""),
  },
  order: (a, b) => b.updated_at.localeCompare(a.updated_at),
  labels: {
    kind: (v) => rows().find((a) => a.kind === v)?.kind_label ?? v,
    status: (v) => STATUS[v] ?? v,
    access: (v) => ACCESS[v] ?? v,
    unopened: (v) => UNOPENED[v] ?? v,
    owner_state: (v) => OWNERS[v] ?? v,
    collection: (v) => mockCollections.find((c) => c.id === v)?.name ?? v,
    project: (v) => assetProjects.find((p) => p.id === v.replace("only:", ""))?.name ?? "No project",
  },
};

const rows = () => liveAssets().map((a) => rowOf(a, attributesOf(a.id)));

/** What the request may see, after the attributes in it. */
function seen(request: Request, own = false): AssetListRow[] {
  const asked = new URL(request.url).searchParams;
  const found = asked.getAll("attr").map((term) => holding(term)).map((h) => (typeof h === "string" ? new Set<string>() : new Set(h.filter((x) => x.kind === "asset").map((x) => x.id))));
  return rows().filter((a) => (!own || a.mine) && found.every((ids) => ids.has(a.id)));
}

/** A filter by something the reader lost is taken off, and named. */
function known(request: Request): { request: Request; removed: string[] } {
  const url = new URL(request.url);
  const removed: string[] = [];
  for (const [name, has] of [["project", (v: string) => v === "none" || assetProjects.some((p) => p.id === v.replace("only:", ""))], ["collection", (v: string) => mockCollections.some((c) => c.id === v)]] as const) {
    const all = url.searchParams.getAll(`f.${name}`);
    const kept = all.filter(has);
    if (kept.length === all.length) continue;
    removed.push(name);
    url.searchParams.delete(`f.${name}`);
    kept.forEach((v) => url.searchParams.append(`f.${name}`, v));
  }
  return { request: new Request(url, { headers: request.headers }), removed };
}

async function answer(asked: Request, items: AssetListRow[], more: object = {}) {
  const { request, removed } = known(asked);
  const res = mockList(request, items, assetList, { removed_filters: removed, ...more });
  if (!res.ok) return res;
  const body = (await res.json()) as { filters: Record<string, { value: string }[]>; total: number; size_bytes?: number };
  if (!body.filters.project) return HttpResponse.json({ ...body, size_bytes: 0 });
  body.filters.project = body.filters.project.filter((v) => !v.value.startsWith("only:") || new URL(request.url).searchParams.getAll("f.project").includes(v.value));
  body.size_bytes = body.total * 41_000;
  return HttpResponse.json(body);
}

interface Bulk {
  action: string;
  asset_ids: string[];
  tags?: string[];
  status?: AssetStatusValue;
  note?: string;
  replaced_by?: string;
  collection_id?: string;
  project_ids?: string[];
  shares?: { shared_with_email?: string; shared_with_persona?: string }[];
}

const sameTag = (a: string) => (b: string) => a.toLowerCase() === b.toLowerCase();
const deny = () => globalThis.localStorage?.getItem("mock-persona") === "analyst";
const VIEW_ONLY = "you have view-only access";
const NOT_YOURS = "only the owner can do this";

/** What each action does to one asset, or why it does not. */
const DOES: Record<string, (id: string, sent: Bulk) => string | undefined> = {
  add_tags: (id, { tags = [] }) => {
    const a = assetNamed(id)!;
    const all = [...a.tags, ...tags.filter((t) => !a.tags.some(sameTag(t)))];
    if (all.length > 20) return "an asset can have up to 20 tags";
    a.tags = all;
    return undefined;
  },
  remove_tags: (id, { tags = [] }) => {
    const a = assetNamed(id)!;
    a.tags = a.tags.filter((t) => !tags.some(sameTag(t)));
    return undefined;
  },
  set_status: (id, { status, note, replaced_by }) => {
    assetNamed(id)!.status = { value: status!, note: note || undefined, replaced_by, set_by: ME, set_at: new Date().toISOString() };
    return undefined;
  },
  clear_status: (id) => {
    delete assetNamed(id)!.status;
    return undefined;
  },
  add_to_collection: (id, { collection_id }) => {
    const c = mockCollections.find((x) => x.id === collection_id);
    if (!c) return "the collection no longer exists";
    const now = factsFor(assetNamed(id)!).collections;
    if (!now.some((x) => x.id === c.id)) now.push({ id: c.id, name: c.name });
    return undefined;
  },
  add_to_project: (id, { project_ids = [] }) => {
    const now = factsFor(assetNamed(id)!).projects;
    for (const p of assetProjects) if (project_ids.includes(p.id) && !now.some((x) => x.id === p.id)) now.push(p);
    return undefined;
  },
  share: (id, { shares = [] }) => {
    const f = factsFor(assetNamed(id)!);
    if (!f.mine && deny()) return NOT_YOURS;
    const people = (f.shared?.people ?? 0) + shares.filter((s) => s.shared_with_email).length;
    f.shared = { ...f.shared!, people, personas: (f.shared?.personas ?? 0) + shares.filter((s) => s.shared_with_persona).length, person: people === 1 ? shares[0]?.shared_with_email : undefined };
    return undefined;
  },
  delete: (id) => {
    const a = assetNamed(id)!;
    if (!factsFor(a).mine && deny()) return NOT_YOURS;
    a.deleted_at = new Date().toISOString();
    return undefined;
  },
};

function doBulk(sent: Bulk) {
  const act = DOES[sent.action];
  const ids = [...new Set(sent.asset_ids)];
  if (!act || ids.length === 0 || ids.length > 500) return problem(400, "name what to do, and 1 to 500 assets");
  const before = ids.map((id) => assetNamed(id)).filter((a) => a !== undefined).map((a) => ({ a, was: structuredClone({ tags: a.tags, status: a.status }), facts: structuredClone(factsFor(a)) }));
  const applied: string[] = [];
  const skipped: { asset_id: string; reason: string }[] = [];
  for (const id of ids) {
    const a = assetNamed(id);
    const why = a ? (factsFor(a).permission === "viewer" && deny() ? VIEW_ONLY : act(id, sent)) : "not found or no access";
    if (why) skipped.push({ asset_id: id, reason: why });
    else applied.push(id);
  }
  const back = () => before.forEach(({ a, was, facts }) => { Object.assign(a, was); Object.assign(factsFor(a), facts); });
  return HttpResponse.json({ action: sent.action, requested: ids.length, applied, skipped, ...(sent.action !== "delete" && applied.length ? { undo: mockUndo(back) } : {}) });
}

/** Who can open an asset, with the reasons, to its owner. */
function whoCanOpen(id: string) {
  const a = assetNamed(id);
  if (!a) return problem(404, "asset not found");
  const { mine, shared } = factsFor(a);
  if (!mine && deny()) return HttpResponse.json({ total: 0, counted: false, named: false, people: [], personas: [], everyone: false, link: false });
  const people = [{ email: ownerOf(a), why: ["Owner"], owner: true }, ...PEOPLE.slice(0, shared?.people ?? 0).map((email) => ({ email, why: ["Shared with them"] }))];
  return HttpResponse.json({ total: people.length, counted: true, named: true, people, personas: shared?.personas ? [{ name: "analyst", why: ["Shared with the persona"] }] : [], everyone: shared?.signed_in ?? false, link: shared?.link ?? false });
}

export const assetListHandlers = [
  http.get(`${PORTAL}/assets/search`, ({ request }) => {
    const found = mockFound(request, liveAssets(), (a) => [a.name, a.description, ...(a.tags ?? [])]);
    return HttpResponse.json({ data: found.map((asset, i) => ({ asset, score: 1 - i * 0.05 })), total: found.length, limit: found.length, offset: 0 });
  }),
  http.get(`${PORTAL}/assets/list`, ({ request }) => {
    const everyone = new URL(request.url).searchParams.get("everyone") === "true";
    if (everyone && deny()) return problem(403, "this list is for administrators");
    return answer(request, everyone ? seen(request).map((a) => ({ ...a, mine: a.owner_email === ME, may_change: true, shared: a.shared ?? { people: 2, personas: 0, signed_in: false, link: false } })) : seen(request));
  }),
  http.get(`${PORTAL}/unused/list`, ({ request }) => {
    const everyone = new URL(request.url).searchParams.get("everyone") === "true";
    if (everyone && deny()) return problem(403, "this list is for administrators");
    return answer(request, seen(request, !everyone), { opens_counted_since: ago(210 * DAY) });
  }),
  http.post(`${PORTAL}/assets/bulk`, async ({ request }) => doBulk((await request.json()) as Bulk)),
  http.get(`${PORTAL}/assets/:id/place`, ({ request, params }) => HttpResponse.json(mockPlace(known(request).request, seen(request, new URL(request.url).searchParams.get("unused") === "true"), assetList, String(params.id)))),
  http.get(`${PORTAL}/assets/:id/who-can-open`, ({ params }) => whoCanOpen(String(params.id))),
];
