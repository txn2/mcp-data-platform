import { http, HttpResponse } from "msw";

import type { ItemKind, ItemRef, ListedItem } from "@/api/portal/hooks/projectItems";
import type { ProjectKind } from "@/api/portal/hooks/projects";
import { isAnalyst, ITEMS, ME, roleOf, store, touch, type Stored } from "../data/projectStore";
import { findSite } from "../data/siteStore";
import { mockList } from "../serverList";
import { mockUndo } from "./shared";
import { nameOf, noProject, problem } from "./projectLists";

// What belongs to a project (#3317), as internal/project/itemlist answers it.

const PORTAL = "/api/v1/portal";
const KINDS: ItemKind[] = ["site", "application", "automation", "asset", "collection", "resource", "resource_folder", "knowledge_page", "prompt", "connection", "webhook_source", "dataset"];

const itemOf = (kind: ProjectKind, id: string) => ({ kind, id, ...(ITEMS[`${kind}:${id}`] ?? { name: id.slice(id.lastIndexOf("/") + 1), facts: {} }) });

/** What the project's team can do with a site stands with the site. */
function teamOn(site: string, project: string) {
  const grant = findSite(site)?.grants.find((g) => g.kind === "team" && g.id === project);
  return grant && { team_access: { [project]: { level: grant.level, environments: grant.environments } } };
}

/** What the reader has on a site: `manages` may share it, `owns` may also change that. */
function mineOn(site: string, project: string) {
  const owns = !isAnalyst() && findSite(site)?.owner === ME;
  return { owns, manages: owns || (!isAnalyst() && teamOn(site, project)?.team_access[project]?.level === "manage") };
}

function rowsOf(s: Stored, top: string): ListedItem[] {
  const { id, name } = s.summary;
  const own = s.links.filter((l) => l.kind !== "secret").map((l) => {
    const item = itemOf(l.kind, l.item);
    return { ...item, kind: l.kind as ItemKind, facts: { ...item.facts, ...(l.kind === "site" && { ...teamOn(l.item, id), ...mineOn(l.item, id) }) }, project: id, project_name: name, below: id !== top || undefined, can_take_out: (id === top && !isAnalyst() && (roleOf(s) === "lead" || (roleOf(s) === "member" && l.kind !== "knowledge_page"))) || undefined };
  });
  return [...own, ...[...store.values()].filter((c) => c.summary.parent_id === id && c.summary.status === "active").flatMap((c) => rowsOf(c, top))];
}

const changed = (i: ListedItem) => String(i.facts.updated_at ?? i.facts.last_event_at ?? "");

function listItems(s: Stored, request: Request) {
  const url = new URL(request.url);
  const every = rowsOf(s, s.summary.id).filter((r, i, all) => all.findIndex((o) => o.kind === r.kind && o.id === r.id) === i);
  const below = every.filter((r) => r.below).length;
  const rows = url.searchParams.get("sub_projects") === "false" ? every.filter((r) => !r.below) : every;
  const each = Number(url.searchParams.get("each") ?? 0);
  if (each) url.searchParams.set("per_page", "1000");
  const list = mockList(new Request(url), rows, {
    text: (r) => [r.name, r.kind, r.below ? r.project_name : "", ...Object.values(r.facts).filter((f) => typeof f === "string").map(String)],
    filters: { kind: (r) => [r.kind] },
    sorts: { name: (a, b) => a.name.localeCompare(b.name), changed: (a, b) => changed(a).localeCompare(changed(b)), owner: (a, b) => (nameOf(String(a.facts.owner ?? "")) ?? "").localeCompare(nameOf(String(b.facts.owner ?? "")) ?? "") },
    order: (a, b) => changed(b).localeCompare(changed(a)),
  }, { below, hidden: s.summary.id === "prj_web" ? 1 : 0, hidden_kinds: s.summary.id === "prj_web" ? { resource: 1 } : {} });
  return each ? firstOfEach(list, each) : list;
}

async function firstOfEach(answer: Response, each: number) {
  const page = (await answer.json()) as { items: ListedItem[] };
  return HttpResponse.json({ ...page, items: KINDS.flatMap((k) => page.items.filter((i) => i.kind === k).slice(0, each)) });
}

const has = (s: Stored, kind: string, item: string) => s.links.some((l) => l.kind === kind && l.item === item);

function changeLinks(s: Stored, items: ItemRef[], unlink: boolean) {
  const skipped = items.flatMap((i) => (!unlink && !ITEMS[`${i.kind}:${i.item}`] && i.item.includes("gone") ? [{ ...i, reason: `no ${i.kind} "${i.item}" that you can open` }] : []));
  const applied = items.filter((i) => !skipped.some((x) => x.item === i.item && x.kind === i.kind) && has(s, i.kind, i.item) === unlink);
  s.links = unlink ? s.links.filter((l) => !applied.some((a) => a.kind === l.kind && a.item === l.item)) : [...s.links, ...applied];
  touch(s);
  return HttpResponse.json({ requested: items.length, applied, skipped });
}

const inProject = (answer: (s: Stored, request: Request) => Response | undefined | Promise<Response | undefined>) => async ({ params, request }: { params: Record<string, string | readonly string[] | undefined>; request: Request }) => {
  const s = store.get(String(params.id));
  return s ? answer(s, request) : noProject();
};

export const projectItemHandlers = [
  http.get(`${PORTAL}/projects/:id/items/list`, inProject(listItems)),
  http.get(`${PORTAL}/projects/:id/items/to-add`, inProject((s) => {
    const recent = [["asset", "ast_research"], ["site", "store-finder"], ["collection", "col-001"], ["connection", "warehouse"], ["prompt", "prompt-001"]] as [ProjectKind, string][];
    return HttpResponse.json({ recent: recent.filter(([k, id]) => !has(s, k, id)).map(([k, id]) => itemOf(k, id)), here: s.links.map((l) => ({ kind: l.kind, id: l.item })) });
  })),
  http.get(`${PORTAL}/projects/:id/items/folders`, inProject((_, request) => {
    const q = (new URL(request.url).searchParams.get("q") ?? "").toLowerCase();
    const items = ["global/documentation", "global/brand"].filter((f) => f.includes(q)).map((f) => itemOf("resource_folder", f));
    return HttpResponse.json({ items, total: items.length });
  })),
  http.post(`${PORTAL}/projects/:id/items/take-out`, inProject(async (s, request) => {
    if (isAnalyst()) return problem(403, "Only a Lead or a Member changes what is in the project.");
    const { kind, id } = (await request.json()) as { kind: string; id: string };
    const was = s.links;
    const site = kind === "site" ? findSite(id) : undefined;
    const grants = site?.grants;
    s.links = was.filter((l) => !(l.kind === kind && l.item === id));
    if (site) site.grants = site.grants.filter((g) => !(g.kind === "team" && g.id === s.summary.id));
    touch(s);
    return HttpResponse.json({ undo: mockUndo(() => { s.links = was; if (site && grants) site.grants = grants; }) });
  })),
  http.post(`${PORTAL}/projects/:id/links`, inProject(async (s, request) => {
    const body = (await request.clone().json()) as { items?: ItemRef[]; unlink?: boolean };
    return body.items && changeLinks(s, body.items, Boolean(body.unlink));
  })),
  http.get(`${PORTAL}/project-webhook-sources`, () => HttpResponse.json({ sources: [itemOf("webhook_source", "email-events")] })),
];
