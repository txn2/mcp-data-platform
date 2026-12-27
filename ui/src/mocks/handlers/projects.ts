import { http, HttpResponse } from "msw";
import type {
  ProjectItem,
  ProjectKind,
  ProjectSummary,
  ProjectUses,
  ProjectView,
} from "@/api/portal/hooks/projects";
import type { AttributeChanges } from "@/api/portal/hooks/attributes";
import { mockConnections } from "../data/system";
import { cardOf, changeItem, groupViews } from "../data/attributeStore";
import { EMPTY_BRIEF, ITEMS, ME, member, page, project, roleOf, store, touch, type Stored } from "../data/projectStore";

// Projects (#2892): the portal routes the Projects pages read and write,
// mirroring internal/project/projecthttp. Module state, so a write within one
// mock session is what the page reads back.
//   GET/POST /portal/projects, GET/PATCH/DELETE /portal/projects/:id, GET /portal/projects/:id/uses
//   POST/DELETE /portal/projects/:id/links, POST /portal/projects/:id/relations, DELETE .../relations/:other
//   GET /portal/projects/:id/knowledge
//   GET /portal/item-projects, GET /portal/project-counts, GET /portal/project-connections
// What a project holds for its attributes is data/attributeStore.ts's.

const PORTAL = "/api/v1/portal";
/** projectsWithin is an active project and, with sub, those below it: what handlers/projectSecrets.ts works secrets out from. */
export function projectsWithin(id: string, sub: boolean): { id: string; name: string; links: { kind: ProjectKind; item: string }[] }[] {
  const s = store.get(id);
  if (!s) return [];
  const below = sub ? [...store.values()].filter((c) => c.summary.parent_id === id && c.summary.status === "active").flatMap((c) => projectsWithin(c.summary.id, true)) : [];
  return [{ id, name: s.summary.name, links: s.links }, ...below];
}

/** activeProjects is every active project's id. */
export const activeProjects = () => [...store.values()].filter((s) => s.summary.status === "active").map((s) => s.summary.id);

/** projectNamed is a project as a filter's results show it: what handlers/attributes.ts answers with. */
export const projectNamed = (id: string) => store.get(id)?.summary;

/** The first Lead of a project, who is shown as its owner. */
export const leadOf = (id: string) => store.get(id)?.members.find((m) => m.role === "lead")?.email;

/** itemNamed is what a linked item is called and where it opens. */
export const itemNamed = (kind: string, id: string): Omit<ProjectItem, "kind" | "id"> => ITEMS[`${kind}:${id}`] ?? { name: id.slice(id.lastIndexOf("/") + 1), facts: {} };

const listed = (s: Stored): ProjectSummary => ({ ...s.summary, role: roleOf(s), parent: s.summary.parent_id ? store.get(s.summary.parent_id)?.summary.name : undefined, attributes: groupViews("project", s.summary.id) });

function itemsOf(s: Stored): Partial<Record<ProjectKind, ProjectItem[]>> {
  const out: Partial<Record<ProjectKind, ProjectItem[]>> = {};
  for (const l of s.links) {
    if (l.kind === "secret") continue; // served with the project's secrets (#3158)
    const it = ITEMS[`${l.kind}:${l.item}`] ?? { name: l.item, facts: {} };
    (out[l.kind] ??= []).push({ kind: l.kind, id: l.item, ...it });
  }
  return out;
}

function view(s: Stored): ProjectView {
  const p = s.summary;
  const parent = p.parent_id ? store.get(p.parent_id) : undefined;
  const inherited = parent ? parent.members.filter((m) => !s.members.some((o) => o.email === m.email && o.persona === m.persona)).map((m) => ({ ...m, from: parent.summary.id, from_name: parent.summary.name })) : [];
  return {
    ...p,
    role: roleOf(s),
    version: String(s.version),
    ...(parent ? { parent: { id: parent.summary.id, name: parent.summary.name, status: parent.summary.status } } : {}),
    attributes: cardOf("project", p.id),
    team: { own: s.members, inherited },
    children: [...store.values()].filter((c) => c.summary.parent_id === p.id).map((c) => ({ id: c.summary.id, name: c.summary.name, status: c.summary.status })),
    related: s.related.map((r) => ({ id: r.other, name: store.get(r.other)?.summary.name ?? r.other, status: store.get(r.other)?.summary.status, label: r.label, label_other: r.label_other })),
    brief: s.pages[0],
    items: itemsOf(s),
    items_hidden: p.id === "prj_web" ? { resource: 1 } : {},
  };
}

// What the work reads and the project does not link (#2996), served on its
// own route (#3000): one named, one counted.
function usesOf(s: Stored): ProjectUses {
  return s.summary.id === "prj_web"
    ? { unlinked: [{ kind: "connection", id: "analytics-db", name: "analytics-db", facts: { kind: "trino" }, used_by: [{ kind: "site", id: "northwind-www", name: "northwind-www" }] }], hidden: 1 }
    : { unlinked: [], hidden: 0 };
}

const notFound = (id: string) => HttpResponse.json({ detail: `no project "${id}" that you are on the team of` }, { status: 404 });
const get = (id: string | readonly string[] | undefined) => store.get(String(id));

export const projectHandlers = [
  http.get(`${PORTAL}/projects`, ({ request }) => {
    const status = new URL(request.url).searchParams.get("status") ?? "active";
    return HttpResponse.json({ projects: [...store.values()].filter((s) => status === "any" || s.summary.status === status).map(listed) });
  }),
  http.post(`${PORTAL}/projects`, async ({ request }) => {
    const body = (await request.json()) as { name?: string; description?: string; parent?: string; attributes?: AttributeChanges };
    const name = (body.name ?? "").trim();
    if (!name) return HttpResponse.json({ detail: "a project has a name" }, { status: 400 });
    const id = `prj_${Math.random().toString(36).slice(2, 8)}`;
    const summary = project(id, name, body.description ?? "", body.parent || undefined);
    const refused = changeItem("project", id, { attributes: body.attributes });
    if (refused) return HttpResponse.json({ detail: refused }, { status: 400 });
    store.set(id, { summary, key: name.replace(/[^A-Za-z]/g, "").slice(0, 3).toUpperCase() || "PRJ", version: 1, members: [member(id, ME, "lead")], links: [], related: [], pages: [page(`kp_${id}_brief`, `About ${name}`, EMPTY_BRIEF)] });
    return HttpResponse.json(summary, { status: 201 });
  }),
  http.get(`${PORTAL}/projects/:id`, ({ params }) => {
    const s = get(params.id);
    return s ? HttpResponse.json(view(s)) : notFound(String(params.id));
  }),
  http.get(`${PORTAL}/projects/:id/uses`, ({ params }) => {
    const s = get(params.id);
    return s ? HttpResponse.json(usesOf(s)) : notFound(String(params.id));
  }),
  http.patch(`${PORTAL}/projects/:id`, async ({ params, request }) => {
    const s = get(params.id);
    if (!s) return notFound(String(params.id));
    const body = (await request.json()) as { name?: string; description?: string; status?: "active" | "archived"; parent?: string };
    const base = request.headers.get("If-Match")?.replace(/"/g, "");
    if (base && base !== String(s.version)) return HttpResponse.json({ type: "urn:mcp-data-platform:problem:changed-since", detail: "Someone else changed this since you opened it.", changed_by: "lisa.chang@example.com", changed_at: "2026-12-24T09:00:00Z" }, { status: 409 });
    if (body.name !== undefined) {
      // The first page follows, unless a person gave it a title.
      const first = s.pages.find((p) => p.id === s.summary.brief_page_id);
      if (first?.title === `About ${s.summary.name}`) first.title = `About ${body.name}`;
      s.summary.name = body.name;
    }
    if (body.description !== undefined) s.summary.description = body.description;
    if (body.status) s.summary.status = body.status;
    if (body.parent !== undefined) s.summary.parent_id = body.parent || undefined;
    touch(s);
    return HttpResponse.json({ ...s.summary, version: String(s.version) });
  }),
  http.delete(`${PORTAL}/projects/:id`, ({ params }) => {
    if ([...store.values()].some((c) => c.summary.parent_id === params.id)) {
      return HttpResponse.json({ detail: "a project with sub-projects is not deleted; move or delete them first" }, { status: 400 });
    }
    return store.delete(String(params.id)) ? new HttpResponse(null, { status: 204 }) : notFound(String(params.id));
  }),
  // The items linked to a project by kind, as the API answers them: narrowed
  // to kind when asked, and with include_sub_projects every sub-project's
  // too, each once, labeled with the nearest project holding it.
  http.get(`${PORTAL}/projects/:id/items`, ({ params, request }) => {
    const s = get(params.id);
    if (!s) return notFound(String(params.id));
    const q = new URL(request.url).searchParams;
    const kind = q.get("kind");
    const order = [s];
    if (q.get("include_sub_projects") === "true") {
      for (let i = 0; i < order.length; i++) order.push(...[...store.values()].filter((c) => c.summary.parent_id === order[i]!.summary.id));
    }
    const items: Partial<Record<ProjectKind, (ProjectItem & { project: string; project_name: string })[]>> = {};
    const seen = new Set<string>();
    for (const p of order) {
      for (const [k, list] of Object.entries(itemsOf(p)) as [ProjectKind, ProjectItem[]][]) {
        if (kind && k !== kind) continue;
        for (const it of list) {
          if (seen.has(`${k}:${it.id}`)) continue;
          seen.add(`${k}:${it.id}`);
          (items[k] ??= []).push({ ...it, project: p.summary.id, project_name: p.summary.name });
        }
      }
    }
    return HttpResponse.json({ items });
  }),
  http.post(`${PORTAL}/projects/:id/links`, async ({ params, request }) => {
    const s = get(params.id);
    if (!s) return notFound(String(params.id));
    const body = (await request.json()) as { kind: ProjectKind; item: string };
    s.links.push({ kind: body.kind, item: body.item });
    return new HttpResponse(null, { status: 204 });
  }),
  http.delete(`${PORTAL}/projects/:id/links`, ({ params, request }) => {
    const s = get(params.id);
    if (!s) return notFound(String(params.id));
    const q = new URL(request.url).searchParams;
    s.links = s.links.filter((l) => !(l.kind === q.get("kind") && l.item === q.get("item")));
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${PORTAL}/projects/:id/relations`, async ({ params, request }) => {
    const s = get(params.id);
    if (!s) return notFound(String(params.id));
    const body = (await request.json()) as { other: string; label: string; label_other?: string };
    s.related.push(body);
    get(body.other)?.related.push({ other: s.summary.id, label: body.label_other ?? body.label, label_other: body.label });
    return new HttpResponse(null, { status: 204 });
  }),
  http.delete(`${PORTAL}/projects/:id/relations/:other`, ({ params }) => {
    const s = get(params.id);
    if (!s) return notFound(String(params.id));
    s.related = s.related.filter((r) => r.other !== params.other);
    const o = get(params.other);
    if (o) o.related = o.related.filter((r) => r.other !== s.summary.id);
    return new HttpResponse(null, { status: 204 });
  }),
  http.get(`${PORTAL}/projects/:id/knowledge`, ({ params }) => {
    const s = get(params.id);
    return s ? HttpResponse.json({ pages: s.pages.map(({ body: _body, ...p }) => p) }) : notFound(String(params.id));
  }),
  // The connections an administrator links to a project, by kind and name.
  http.get(`${PORTAL}/project-connections`, () =>
    HttpResponse.json({ connections: mockConnections.map((c) => ({ kind: "connection", id: `${c.kind}/${c.name}`, name: c.name, facts: { kind: c.kind } })) }),
  ),
  http.get(`${PORTAL}/item-projects`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const many = q.get("items");
    if (many !== null) {
      const items: Record<string, { id: string; name: string }[]> = {};
      for (const item of many.split(",").filter(Boolean)) {
        items[item] = [...store.values()].filter((s) => s.links.some((l) => l.kind === q.get("kind") && l.item === item)).map((s) => ({ id: s.summary.id, name: s.summary.name }));
      }
      return HttpResponse.json({ items });
    }
    const projects = [...store.values()].filter((s) => s.links.some((l) => l.kind === q.get("kind") && l.item === q.get("item"))).map((s) => s.summary);
    return HttpResponse.json({ projects });
  }),
  http.get(`${PORTAL}/project-counts`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const kind = q.get("kind");
    const sub = q.get("sub") !== "0";
    const within = (id: string): string[] => [id, ...(sub ? [...store.values()].filter((c) => c.summary.parent_id === id).flatMap((c) => within(c.summary.id)) : [])];
    const counts: Record<string, number> = {};
    for (const s of store.values()) {
      if (s.summary.status !== "active") continue;
      const items = new Set(within(s.summary.id).flatMap((id) => (store.get(id)?.links ?? []).filter((l) => l.kind === kind).map((l) => l.item)));
      counts[s.summary.id] = items.size;
    }
    return HttpResponse.json({ counts });
  }),
];
