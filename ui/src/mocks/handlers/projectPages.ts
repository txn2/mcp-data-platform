import { http, HttpResponse } from "msw";

import type { OldPage, PageArrangement, PageRow, PageWrite } from "@/api/portal/hooks/projectPages";
import type { KnowledgePage } from "@/api/portal/types";
import { mockKnowledgePages } from "../data/knowledgePages";
import { DANA, isAnalyst, ME, page, roleOf, store, touch, type Stored, type StoredPage } from "../data/projectStore";
import { itemView, live } from "../data/workStore";
import { noProject, problem } from "./projectLists";
import { mockUndo } from "./shared";

// The knowledge of a project (#3323, #3324), as internal/project/pages answers it.

const PORTAL = "/api/v1/portal";
const GONE = "This page was deleted or you do not have access to its project.";

/** Texts before the ones that are kept now, by page. */
const former = new Map<string, OldPage[]>();
const arranged = new Map<string, PageArrangement>();

const now = () => new Date().toISOString();
const writes = (s: Stored) => roleOf(s) !== "viewer";
const briefOf = (s: Stored) => s.pages.find((p) => p.id === s.summary.brief_page_id);

/** Each page before those under it, the brief first. */
function drawn(s: Stored, under = "", depth = 0): (StoredPage & { depth: number })[] {
  const here = s.pages.filter((p) => (p.parent_page_id ?? "") === under);
  const brief = briefOf(s);
  return here.sort((a, b) => Number(b === brief) - Number(a === brief)).flatMap((p) => [{ ...p, depth }, ...drawn(s, p.id, depth + 1)]);
}

const plain = (body: string) => body.replace(/[#*`|>[\]]|---/g, " ").replace(/\s+/g, " ").trim();

function passageOf(body: string, q: string): string | undefined {
  const text = plain(body);
  const at = text.toLowerCase().indexOf(q.toLowerCase());
  return at < 0 ? undefined : text.slice(Math.max(0, at - 30), at + 90);
}

const row = ({ body, ...p }: StoredPage & { depth?: number }, q = ""): PageRow => ({ ...p, version: p.version ?? 1, updated_at: p.updated_at ?? "", ...(q && { passage: passageOf(body ?? "", q) }) });

const finds = (p: { title: string; summary?: string; tags?: string[]; body?: string }, q: string) => !q || [p.title, p.summary, ...(p.tags ?? []), plain(p.body ?? "")].some((t) => t?.toLowerCase().includes(q.toLowerCase()));

function linkedOf(s: Stored): StoredPage[] {
  const { order, pinned } = arranged.get(s.summary.id) ?? { order: [], pinned: "" };
  const at = (id: string) => (order.includes(id) ? order.indexOf(id) : order.length);
  return s.links
    .filter((l) => l.kind === "knowledge_page")
    .flatMap((l) => mockKnowledgePages.filter((k) => k.id === l.item))
    .sort((a, b) => Number(b.id === pinned) - Number(a.id === pinned) || at(a.id) - at(b.id) || a.title.localeCompare(b.title))
    .map((k) => ({ id: k.id, title: k.title, summary: k.summary, tags: k.tags, body: k.body, version: k.current_version, updated_by: k.updated_by, updated_at: k.updated_at }));
}

function versionsOf(p: StoredPage): OldPage[] {
  const at = (minutes: number) => new Date(Date.parse(p.updated_at ?? now()) - minutes * 60_000).toISOString();
  const lines = (p.body ?? "").split("\n");
  const made = former.get(p.id) ?? Array.from({ length: (p.version ?? 1) - 1 }, (_, i) => ({ version: i + 1, title: p.title, summary: p.summary, tags: p.tags, body: lines.slice(0, Math.max(1, lines.length - 2 * ((p.version ?? 1) - 1 - i))).join("\n"), change_summary: i ? "" : "First draft", created_by: i === 2 ? undefined : i % 2 ? DANA : ME, created_at: at(1440 * ((p.version ?? 1) - i)), by_agent: i === 1 }));
  former.set(p.id, made);
  return [...made, { version: p.version ?? 1, title: p.title, summary: p.summary, tags: p.tags, body: p.body ?? "", created_by: p.updated_by ?? ME, created_at: p.updated_at ?? now(), current: true }].reverse();
}

const under = (s: Stored, id: string): string[] => s.pages.filter((p) => p.parent_page_id === id).flatMap((p) => [p.id, ...under(s, p.id)]);

function place(s: Stored, p: StoredPage, to: { under: string; before: string }) {
  if (p === briefOf(s)) return problem(400, "The page about the project stays its first page.");
  if (to.under === p.id || under(s, p.id).includes(to.under)) return problem(400, "A page cannot stand under itself, or under a page below it.");
  s.pages = s.pages.filter((x) => x !== p);
  p.parent_page_id = to.under || undefined;
  const at = to.before ? s.pages.findIndex((x) => x.id === to.before) : -1;
  s.pages.splice(at < 0 ? s.pages.length : at, 0, p);
  return undefined;
}

/** A page of a project as the rest of Knowledge reads it. */
export function mockProjectPage(id: string): KnowledgePage | undefined {
  const home = [...store.values()].find((s) => s.pages.some((x) => x.id === id));
  const p = home?.pages.find((x) => x.id === id);
  return p && { id, slug: id, project_id: home?.summary.id, title: p.title, summary: p.summary ?? "", body: p.body ?? "", tags: p.tags ?? [], created_by: ME, updated_by: p.updated_by ?? ME, current_version: p.version ?? 1, created_at: p.updated_at ?? "", updated_at: p.updated_at ?? "" };
}

type Answer = (s: Stored, request: Request, page: StoredPage) => Response | Promise<Response>;

const at = (id: unknown) => store.get(String(id));

/** `page` is there for a route that names one. */
const inProject = (answer: Answer, change = false) => async ({ params, request }: { params: Record<string, string | readonly string[] | undefined>; request: Request }) => {
  const s = at(params.id);
  if (!s) return noProject();
  if (change && (!writes(s) || isAnalyst())) return problem(403, "You read this project. A Lead can make you a Member.");
  const p = params.page ? s.pages.find((x) => x.id === params.page) : undefined;
  if (params.page && !p) return problem(404, GONE);
  return answer(s, request, p!);
};

const usedBy = (s: Stored, p: StoredPage) => (p.id === "kp_web_tills" ? live(s.summary.id).slice(0, 2).map((x) => itemView(x)).map((w) => ({ id: w.id, reference: w.reference, title: w.title })) : []);

const ONE = `${PORTAL}/projects/:id/pages/:page`;

export const projectPageHandlers = [
  http.get(`${PORTAL}/projects/:id/pages/list`, inProject((s, request) => {
    const q = (new URL(request.url).searchParams.get("q") ?? "").trim();
    return HttpResponse.json({
      own: drawn(s).filter((p) => finds(p, q)).map((p) => row(p, q)),
      linked: linkedOf(s).filter((p) => finds(p, q)).map((p) => ({ ...row(p, q), path: `/portal/knowledge/pages/${p.id}`, ...(p.id === "kp-seed-2" && { section: [{ id: "kp-seed-1", title: "Numbers" }] }) })),
      hidden: 0,
      brief_page_id: briefOf(s)?.id ?? "",
      pinned_page_id: arranged.get(s.summary.id)?.pinned ?? "",
      can_write: writes(s) && !isAnalyst(),
      can_arrange: roleOf(s) === "lead" && !isAnalyst(),
    });
  })),
  http.post(`${PORTAL}/projects/:id/pages`, inProject(async (s, request) => {
    const sent = (await request.json()) as Partial<PageWrite> & { title: string; brief?: boolean };
    if (s.pages.some((p) => p.title.toLowerCase() === sent.title.toLowerCase())) return problem(409, "A page with this title is there already.", { field: "title" });
    const made = page(`kp_${Math.random().toString(36).slice(2, 8)}`, sent.title, sent.body ?? "", ME, { updated_at: now(), summary: sent.summary, tags: sent.tags, parent_page_id: sent.under || undefined });
    s.pages.push(made);
    if (sent.brief) s.summary.brief_page_id = made.id;
    touch(s);
    return HttpResponse.json({ ...row(made), body: made.body });
  }, true)),
  http.get(ONE, inProject((s, _, p) => HttpResponse.json({ ...row(drawn(s).find((x) => x.id === p.id)!), body: p.body, used_by: usedBy(s, p) }))),
  http.put(ONE, inProject(async (s, request, p) => {
    if (request.headers.get("If-Match") !== `"${p.version ?? 1}"`) return problem(409, "It changed since you opened it.", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: p.updated_by, changed_at: p.updated_at });
    const sent = (await request.json()) as PageWrite;
    if (sent.under !== undefined && sent.under !== (p.parent_page_id ?? "")) {
      const refused = place(s, p, { under: sent.under, before: "" });
      if (refused) return refused;
    }
    former.set(p.id, versionsOf(p).reverse().map((v) => ({ ...v, current: false })));
    Object.assign(p, { title: sent.title, summary: sent.summary, body: sent.body, tags: sent.tags, updated_by: ME, updated_at: now(), version: (p.version ?? 1) + 1 });
    touch(s);
    return HttpResponse.json({ ...row(p), body: p.body });
  }, true)),
  http.delete(ONE, inProject((s, request, p) => {
    const was = [...s.pages.map((x) => ({ ...x }))];
    const below = new URL(request.url).searchParams.get("below") === "delete" ? under(s, p.id) : [];
    s.pages = s.pages.filter((x) => x !== p && !below.includes(x.id)).map((x) => (x.parent_page_id === p.id ? { ...x, parent_page_id: p.parent_page_id } : x));
    touch(s);
    return HttpResponse.json({ pages: 1 + below.length, moved: [], undo: mockUndo(() => { s.pages = was; }) });
  }, true)),
  http.post(`${ONE}/move`, inProject(async (s, request, p) => place(s, p, (await request.json()) as { under: string; before: string }) ?? HttpResponse.json(row(p)), true)),
  http.get(`${ONE}/versions/list`, inProject((_, request, p) => {
    const from = Number(new URL(request.url).searchParams.get("offset") ?? 0);
    const all = versionsOf(p);
    return HttpResponse.json({ versions: all.slice(from, from + 50).map(({ body: _body, ...v }) => v), total: all.length });
  })),
  http.get(`${ONE}/versions/:version`, ({ params }) => {
    const p = at(params.id)?.pages.find((x) => x.id === params.page);
    const v = p && versionsOf(p).find((x) => x.version === Number(params.version));
    return v ? HttpResponse.json(v) : problem(404, GONE);
  }),
  http.put(`${PORTAL}/projects/:id/page-arrangement`, inProject(async (s, request) => {
    arranged.set(s.summary.id, (await request.json()) as PageArrangement);
    return HttpResponse.json({});
  }, true)),
];
