import { http, HttpResponse } from "msw";
import type {
  ProjectItem,
  ProjectKind,
  ProjectMember,
  ProjectPage,
  ProjectSummary,
  ProjectUses,
  ProjectView,
} from "@/api/portal/hooks/projects";
import type { AttributeChanges } from "@/api/portal/hooks/attributes";
import { mockConnections } from "../data/system";
import { cardOf, changeItem, groupViews } from "../data/attributeStore";

// Projects (#2892): the portal routes the Projects pages read and write,
// mirroring internal/project/projecthttp. Module state, so a write within one
// mock session is what the page reads back. The mock caller leads every
// project.
//   GET/POST /portal/projects, GET/PATCH/DELETE /portal/projects/:id, GET /portal/projects/:id/uses
//   PUT/DELETE /portal/projects/:id/members
//   POST/DELETE /portal/projects/:id/links, POST /portal/projects/:id/relations, DELETE .../relations/:other
//   GET/POST /portal/projects/:id/knowledge, GET .../knowledge/:page
//   GET /portal/item-projects, GET /portal/project-counts, GET /portal/project-connections
// What a project holds for its attributes is data/attributeStore.ts's.

const PORTAL = "/api/v1/portal";
const NOW = "2026-12-08T15:00:00Z";
const ME = "admin@example.com";

interface Stored {
  summary: Omit<ProjectSummary, "attributes" | "parent">;
  members: ProjectMember[];
  links: { kind: ProjectKind; item: string }[];
  related: { other: string; label: string }[];
  pages: ProjectPage[];
}

const page = (id: string, title: string, body: string, by = ME): ProjectPage => ({ id, title, body, updated_by: by, updated_at: NOW, version: 1 });

const member = (project: string, email: string, role: ProjectMember["role"], persona = ""): ProjectMember => ({
  project_id: project,
  ...(email ? { email } : {}),
  ...(persona ? { persona } : {}),
  role,
  added_by: ME,
  added_at: NOW,
});

const project = (id: string, name: string, description: string, parent?: string): Stored["summary"] => ({
  id,
  name,
  description,
  status: "active",
  ...(parent ? { parent_id: parent } : {}),
  brief_page_id: `kp_${id}_brief`,
  created_by: ME,
  created_at: NOW,
  updated_at: NOW,
  role: "lead",
});

const store = new Map<string, Stored>();

function seed() {
  store.set("prj_acme", {
    summary: project("prj_acme", "Northwind", "Everything the team does for Northwind."),
    members: [member("prj_acme", ME, "lead"), member("prj_acme", "", "member", "analyst")],
    links: [{ kind: "connection", item: "warehouse" }],
    related: [],
    pages: [page("kp_prj_acme_brief", "Brief", "**Goal.** Keep Northwind's reporting and website in one place.")],
  });
  store.set("prj_web", {
    summary: project("prj_web", "Northwind website", "Replace the public site and add booking.", "prj_acme"),
    members: [member("prj_web", ME, "lead"), member("prj_web", "dana@example.com", "member"), member("prj_web", "lee@example.com", "viewer")],
    links: [
      { kind: "site", item: "northwind-www" },
      { kind: "application", item: "booking" },
      { kind: "automation", item: "scr_sync" },
      { kind: "asset", item: "ast_sitemap" },
      { kind: "asset", item: "ast_research" },
      { kind: "collection", item: "col_brand" },
      { kind: "prompt", item: "brand-voice" },
      { kind: "secret", item: "portal_mfa" },
    ],
    related: [{ other: "prj_report", label: "shares the booking data" }],
    pages: [
      page("kp_prj_web_brief", "Brief", "**Goal.** Customers book a session in three taps, on any phone, by March 1.\n\n**Where we are.** Sitemap waiting on sign-off.\n\n**Decisions.** Booking runs on our own application."),
      page("kp_web_decisions", "Decisions", "- Logo option C\n- Booking on our own application", "dana@example.com"),
      { ...page("kp_web_launch", "Launch checklist", "1. DNS\n2. Redirects\n3. Analytics"), parent_page_id: "kp_web_decisions" },
    ],
  });
  store.set("prj_report", {
    summary: project("prj_report", "Quarterly reporting", "The board pack each quarter."),
    members: [member("prj_report", ME, "lead")],
    links: [],
    related: [{ other: "prj_web", label: "shares the booking data" }],
    pages: [page("kp_prj_report_brief", "Brief", "**Goal.** The board pack, on time.")],
  });
}
seed();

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

/** itemNamed is what a linked item is called and where it opens. */
export const itemNamed = (kind: string, id: string): Omit<ProjectItem, "kind" | "id"> => ITEMS[`${kind}:${id}`] ?? { name: id.slice(id.lastIndexOf("/") + 1), facts: {} };

const listed = (s: Stored): ProjectSummary => ({ ...s.summary, parent: s.summary.parent_id ? store.get(s.summary.parent_id)?.summary.name : undefined, attributes: groupViews("project", s.summary.id) });

const ITEMS: Record<string, Omit<ProjectItem, "kind" | "id">> = {
  "site:northwind-www": { name: "northwind-www", path: "/portal/sites/northwind-www", facts: { description: "Public website", environments: "2", owner: "dana@example.com", updated_at: NOW } },
  "application:booking": { name: "booking", path: "/portal/applications/app-shop", facts: { description: "Booking pages and their back end", release: 5, owner: ME } },
  "automation:scr_sync": { name: "Nightly inventory sync", path: "/portal/automations/scr_sync", facts: { description: "Copies stock levels into the booking database", owner: ME } },
  "asset:ast_sitemap": { name: "Sitemap and flows", path: "/portal/assets/ast_sitemap", facts: { type: "text/html", owner: ME, updated_at: NOW } },
  "asset:ast_research": { name: "Competitor research", path: "/portal/assets/ast_research", facts: { type: "text/markdown", owner: "dana@example.com", updated_at: "2026-11-18T10:00:00Z" } },
  "collection:col_brand": { name: "Brand collection", path: "/portal/collections/col_brand", facts: { owner: ME, updated_at: NOW } },
  "prompt:brand-voice": { name: "Write product copy in the brand voice", path: "/portal/prompts/brand-voice", facts: { owner: "dana@example.com" } },
  "site:marketing": { name: "marketing", path: "/portal/sites/marketing", facts: { owner: "jane.doe@example.com", updated_at: NOW } },
  "application:shop": { name: "shop", path: "/portal/applications/shop", facts: { owner: "sarah.chen@example.com" } },
  "automation:script-001": { name: "Daily Sales Report", path: "/portal/automations/script-001", facts: { owner: "sarah.chen@example.com" } },
  "asset:ast-001": { name: "Q4 Revenue Dashboard", path: "/portal/assets/ast-001", facts: { owner: "alice@example.com", updated_at: NOW } },
  "collection:col-001": { name: "Q4 Performance Review", path: "/portal/collections/col-001", facts: { owner: "alice@example.com", updated_at: NOW } },
  "knowledge_page:kp-seed-1": { name: "Fiscal Calendar", path: "/portal/knowledge/pages/kp-seed-1", facts: { updated_at: NOW } },
  "prompt:prompt-001": { name: "Discover Data Domains", path: "/portal/prompts/prompt-001", facts: {} },
  "resource:res-001": { name: "SQL Style Guide", path: "/portal/resources/res-001", facts: { owner: "sarah.chen@example.com", updated_at: NOW } },
  "resource_folder:global/documentation": { name: "documentation", path: "/portal/resources?scope=global&folder=documentation", facts: {} },
  "connection:trino/acme-warehouse": { name: "acme-warehouse", path: "/portal/admin/connections?kind=trino&name=acme-warehouse", facts: { kind: "trino" } },
  "webhook_source:email-events": { name: "email-events", path: "/portal/admin/webhooks/email-events", facts: {} },
  "connection:warehouse": { name: "warehouse", path: "/portal/apis", facts: { kind: "trino", description: "The data warehouse" } },
};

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
    role: "lead",
    ...(parent ? { parent: { id: parent.summary.id, name: parent.summary.name, status: parent.summary.status } } : {}),
    attributes: cardOf("project", p.id),
    team: { own: s.members, inherited },
    children: [...store.values()].filter((c) => c.summary.parent_id === p.id).map((c) => ({ id: c.summary.id, name: c.summary.name, status: c.summary.status })),
    related: s.related.map((r) => ({ id: r.other, name: store.get(r.other)?.summary.name ?? r.other, label: r.label })),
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
    store.set(id, { summary, members: [member(id, ME, "lead")], links: [], related: [], pages: [page(`kp_${id}_brief`, "Brief", "**Goal.**\n\n**Where we are.**\n\n**Decisions.**")] });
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
    if (body.name !== undefined) s.summary.name = body.name;
    if (body.description !== undefined) s.summary.description = body.description;
    if (body.status) s.summary.status = body.status;
    if (body.parent !== undefined) s.summary.parent_id = body.parent || undefined;
    s.summary.updated_at = new Date().toISOString();
    return HttpResponse.json(s.summary);
  }),
  http.delete(`${PORTAL}/projects/:id`, ({ params }) => {
    if ([...store.values()].some((c) => c.summary.parent_id === params.id)) {
      return HttpResponse.json({ detail: "a project with sub-projects is not deleted; move or delete them first" }, { status: 400 });
    }
    return store.delete(String(params.id)) ? new HttpResponse(null, { status: 204 }) : notFound(String(params.id));
  }),
  http.put(`${PORTAL}/projects/:id/members`, async ({ params, request }) => {
    const s = get(params.id);
    if (!s) return notFound(String(params.id));
    const body = (await request.json()) as { email?: string; persona?: string; role: ProjectMember["role"] };
    const m = member(s.summary.id, body.email ?? "", body.role, body.persona ?? "");
    s.members = [...s.members.filter((o) => !((o.email ?? "") === (body.email ?? "") && (o.persona ?? "") === (body.persona ?? ""))), m];
    return HttpResponse.json(m);
  }),
  http.delete(`${PORTAL}/projects/:id/members`, ({ params, request }) => {
    const s = get(params.id);
    if (!s) return notFound(String(params.id));
    const q = new URL(request.url).searchParams;
    s.members = s.members.filter((o) => !((o.email ?? "") === (q.get("email") ?? "") && (o.persona ?? "") === (q.get("persona") ?? "")));
    return new HttpResponse(null, { status: 204 });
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
    const body = (await request.json()) as { other: string; label: string };
    s.related.push(body);
    get(body.other)?.related.push({ other: s.summary.id, label: body.label });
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
  http.post(`${PORTAL}/projects/:id/knowledge`, async ({ params, request }) => {
    const s = get(params.id);
    if (!s) return notFound(String(params.id));
    const body = (await request.json()) as { title: string; body: string; parent_page_id?: string };
    const id = `kp_${Math.random().toString(36).slice(2, 8)}`;
    s.pages.push({ ...page(id, body.title, body.body), ...(body.parent_page_id ? { parent_page_id: body.parent_page_id } : {}) });
    return HttpResponse.json({ id }, { status: 201 });
  }),
  http.get(`${PORTAL}/projects/:id/knowledge/:page`, ({ params }) => {
    const p = get(params.id)?.pages.find((x) => x.id === params.page);
    return p ? HttpResponse.json(p) : HttpResponse.json({ detail: "no such page in this project" }, { status: 404 });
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
