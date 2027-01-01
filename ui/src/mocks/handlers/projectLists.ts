import { http, HttpResponse } from "msw";

import type { ProjectHeader, ProjectLead, ProjectRow } from "@/api/portal/hooks/projectHeader";
import type { ListedAttribute } from "@/api/portal/hooks/projectList";
import type { ProjectMember } from "@/api/portal/hooks/projects";
import { groups, groupViews } from "../data/attributeStore";
import { isAnalyst, ME, roleOf, store, touch, type Stored } from "../data/projectStore";
import { topicCounts } from "../data/topicStore";
import { mockDirectoryUsers } from "../data/users";
import { projectWorkCounts } from "../data/workStore";
import { mockList, type MockList } from "../serverList";

// The list of projects (#3315), the top of a project's page (#3316) and its
// team (#3327), as internal/project/projectlist and team answer them.

const PORTAL = "/api/v1/portal";

/** How many people each persona has. */
const PERSONAS: Record<string, string[]> = {
  analyst: ["emily.watson@example.com", "jennifer.martinez@example.com", "kevin.wilson@example.com"],
  admin: ["david.park@example.com", "rachel.thompson@example.com"],
};
const RANK: Record<string, number> = { viewer: 1, member: 2, lead: 3 };

export const nameOf = (email?: string) => {
  const u = mockDirectoryUsers.find((x) => x.email === email);
  return u && (u.first_name || u.last_name) ? `${u.first_name} ${u.last_name}`.trim() : email;
};

export const problem = (status: number, detail: string, more: object = {}) => HttpResponse.json({ type: "about:blank", title: detail, status, detail, ...more }, { status });
export const noProject = () => problem(404, "no project by that id that you are on the team of");

/** The projects above one, the top one first. */
function above(s: Stored): Stored[] {
  const up = s.summary.parent_id ? store.get(s.summary.parent_id) : undefined;
  return up ? [...above(up), up] : [];
}

const below = (id: string) => [...store.values()].filter((s) => s.summary.parent_id === id);
const heightOf = (id: string): number => 1 + Math.max(0, ...below(id).map((s) => heightOf(s.summary.id)));

function leadsOf(s: Stored): ProjectLead[] {
  const own = s.members.filter((m) => m.role === "lead").map((m) => ({ ...(m.email ? { email: m.email, name: nameOf(m.email) } : { persona: m.persona, name: m.persona }) }));
  const inherited = above(s).flatMap((u) => u.members.filter((m) => m.role === "lead" && m.email).map((m) => ({ email: m.email, name: nameOf(m.email), from: u.summary.name, inherited: true })));
  return own.length > 0 ? own : inherited;
}

/** Everyone on the team, also through a persona and through the projects above, with the strongest role. */
export function peopleOf(s: Stored): { email: string; name: string; role: ProjectMember["role"] }[] {
  const found = new Map<string, ProjectMember["role"]>();
  for (const m of [s, ...above(s)].flatMap((x) => x.members)) {
    for (const email of m.email ? [m.email] : (PERSONAS[m.persona ?? ""] ?? [])) {
      if ((RANK[found.get(email) ?? ""] ?? 0) < RANK[m.role]!) found.set(email, m.role);
    }
  }
  return [...found].map(([email, role]) => ({ email, name: nameOf(email) ?? email, role })).sort((a, b) => a.name.localeCompare(b.name));
}

function rowOf(s: Stored): ProjectRow {
  const { summary: p } = s;
  const up = above(s);
  const { open, late } = projectWorkCounts(p.id);
  return {
    ...p,
    role: roleOf(s),
    key: s.key,
    path: up.map((u) => ({ id: u.summary.id, name: u.summary.name })),
    ...(s.hiddenAbove ? { parent_hidden: true } : {}),
    level: up.length,
    depth: up.length + (s.hiddenAbove ? 1 : 0),
    leads: leadsOf(s),
    people: peopleOf(s).length,
    open,
    late,
    attributes: groupViews("project", p.id),
    version: String(s.version),
  };
}

const RANGES = ["money", "number", "whole_number", "duration", "date"];

/** The project attributes a list can be narrowed, ordered and shown by. */
const listed = (rows: ProjectRow[]): ListedAttribute[] =>
  groups.filter((g) => g.kinds.includes("project")).flatMap((g) =>
    g.attributes.filter((a) => !a.retired).map((a) => {
      const name = `a:${g.key}.${a.key}`;
      return { name, label: a.label, group: g.label, type: a.type, show_in_lists: a.show_in_lists, unit: a.unit, currency: a.currency, range: RANGES.includes(a.type), held: rows.filter((r) => valuesOf(r, name).some((v) => v !== "")).length };
    }),
  );

function valuesOf(row: ProjectRow, name: string): string[] {
  const [group, key] = name.slice(2).split(".");
  const held = row.attributes?.find((g) => g.key === group)?.attributes.find((a) => a.key === key)?.values ?? [];
  return held.length > 0 ? held.map((v) => (typeof v.value === "object" && v.value ? String(v.value.amount) : String(v.value ?? ""))) : [""];
}

const within = (want: string, value: string) => {
  const [from = "", to = ""] = want.split("..");
  if (value === "") return false;
  const [n, a, b] = /^\d{4}-/.test(value) ? [value, from, to] : [Number(value), from && Number(from), to && Number(to)];
  return (a === "" || n >= a) && (b === "" || n <= b);
};

const by = (of: (r: ProjectRow) => string | number) => (a: ProjectRow, b: ProjectRow) => {
  const [x, y] = [of(a), of(b)];
  return typeof x === "number" && typeof y === "number" ? x - y : String(x).localeCompare(String(y));
};

/** When the reader last opened each project. The ones left out they never opened. */
const OPENED: Record<string, string> = { prj_report: "2026-12-27T09:00:00Z", prj_web: "2026-12-26T15:00:00Z" };

/** The last opened first or last. Those never opened stay behind them, the last changed first. */
const byOpened = (down: boolean) => (a: ProjectRow, b: ProjectRow): number => {
  const [x, y] = [OPENED[a.id], OPENED[b.id]];
  if (x && y) return x.localeCompare(y);
  return (down ? -1 : 1) * (Number(!x) - Number(!y) || b.updated_at.localeCompare(a.updated_at));
};

function listOf(rows: ProjectRow[], attributes: ListedAttribute[], asked: URLSearchParams): MockList<ProjectRow> {
  const chosen = (name: string) => asked.getAll(`f.${name}`);
  return {
    named: (p) => p.name,
    text: (p) => [p.key, p.description, ...p.leads.map((l) => l.persona), ...attributes.flatMap((a) => valuesOf(p, a.name))],
    owners: (p) => p.leads.map((l) => ({ address: l.email, name: l.name })),
    filters: {
      status: (p) => [p.status],
      role: (p) => [p.role || "admin"],
      led: (p) => p.leads.map((l) => l.email ?? `persona:${l.persona}`),
      parent: (p) => [p.parent_hidden ? "hidden" : (p.parent_id ?? "")],
      late: (p) => (p.late > 0 ? ["yes"] : []),
      ...Object.fromEntries(attributes.map((a) => [a.name, (p: ProjectRow) => [...valuesOf(p, a.name), ...chosen(a.name).filter((w) => w.includes("..") && valuesOf(p, a.name).some((v) => within(w, v)))]])),
    },
    sorts: {
      name: by((p) => p.name), led: by((p) => p.leads[0]?.name ?? ""), role: by((p) => p.role), late: by((p) => p.late), open: by((p) => p.open),
      people: by((p) => p.people), key: by((p) => p.key), updated: by((p) => p.updated_at), purpose: by((p) => p.description), opened: byOpened(asked.get("sort") === "-opened"),
      ...Object.fromEntries(attributes.map((a) => [a.name, by((p) => valuesOf(p, a.name)[0]!)])),
    },
    labels: { led: (v) => nameOf(v) ?? v, parent: (v) => rows.find((r) => r.id === v)?.name ?? v },
  };
}

/** Each project before the ones in it. */
function inTree(rows: ProjectRow[], parent?: string): ProjectRow[] {
  const here = rows.filter((r) => (parent ? r.parent_id === parent : !r.parent_id)).sort((a, b) => a.name.localeCompare(b.name));
  return here.flatMap((r) => [r, ...inTree(rows, r.id)]);
}

function headerOf(s: Stored): ProjectHeader {
  const mine = roleOf(s);
  const own = s.members.find((m) => m.email === ME);
  const through = !own && !isAnalyst() ? above(s).find((u) => u.members.some((m) => m.email === ME)) : undefined;
  const leads = s.members.filter((m) => m.role === "lead");
  return {
    ...rowOf(s),
    sub_projects: below(s.summary.id).map(({ summary: c }) => ({ id: c.id, name: c.name, status: c.status })),
    height: heightOf(s.summary.id),
    topics: topicCounts(s.summary.id),
    you: isAnalyst()
      ? { role: mine, persona: "analyst", project_id: s.summary.id, project_name: s.summary.name, named: false }
      : { role: mine, project_id: (through ?? s).summary.id, project_name: (through ?? s).summary.name, named: Boolean(own), only_lead: leads.length === 1 && leads[0]!.email === ME },
  };
}

const teamLine = (m: ProjectMember) => ({
  ...m,
  ...(m.email ? { name: nameOf(m.email) } : { people: (PERSONAS[m.persona ?? ""] ?? []).length }),
  ...(m.email === "olivia.brooks@example.com" ? { never_signed_in: true } : {}),
});

const sameLine = (a: Partial<ProjectMember>, b: Partial<ProjectMember>) => (a.email ?? "") === (b.email ?? "") && (a.persona ?? "") === (b.persona ?? "");

/** The team after some lines are set and others taken off. */
const teamAfter = (s: Stored, set: Partial<ProjectMember>[], remove: Partial<ProjectMember>[]): ProjectMember[] => [
  ...s.members.filter((m) => !remove.some((r) => sameLine(r, m))).map((m) => ({ ...m, role: set.find((x) => sameLine(x, m))?.role ?? m.role })),
  ...set.filter((x) => !s.members.some((m) => sameLine(m, x))).map((x) => ({ project_id: s.summary.id, role: x.role ?? "viewer", email: x.email, persona: x.persona, added_by: ME, added_at: new Date().toISOString() })),
];

const get = (id: unknown) => store.get(String(id));

export const projectListHandlers = [
  http.get(`${PORTAL}/projects/list`, ({ request }) => {
    const rows = inTree([...store.values()].map(rowOf));
    const attributes = listed(rows);
    const url = new URL(request.url);
    const gone = [...url.searchParams.keys()].filter((k) => k.startsWith("f.a:") && !attributes.some((a) => `f.${a.name}` === k));
    for (const k of gone) url.searchParams.delete(k);
    return mockList(new Request(url), rows, listOf(rows, attributes, url.searchParams), { attributes, removed_filters: gone.map((k) => k.slice(2)) });
  }),
  http.get(`${PORTAL}/projects/:id/header`, ({ params }) => {
    if (params.id === "prj_deleted") return problem(410, "This project was deleted. The sites, assets and tables that were linked to it are not affected.", { type: "urn:mcp-data-platform:problem:project-deleted", name: "Harbor Street", deleted_by: "marcus.johnson@example.com", deleted_at: "2026-12-20T10:00:00Z" });
    const s = get(params.id);
    return s ? HttpResponse.json(headerOf(s)) : noProject();
  }),
  http.get(`${PORTAL}/projects/:id/people`, ({ params, request }) => {
    const s = get(params.id);
    if (!s) return noProject();
    const q = new URL(request.url).searchParams;
    const persona = q.get("persona");
    const text = (q.get("q") ?? "").toLowerCase();
    const people = peopleOf(s).filter((p) => (!persona || PERSONAS[persona]?.includes(p.email)) && `${p.name} ${p.email}`.toLowerCase().includes(text));
    return HttpResponse.json({ people, total: people.length });
  }),
  http.get(`${PORTAL}/projects/:id/team`, ({ params }) => {
    const s = get(params.id);
    if (!s) return noProject();
    const up = above(s).reverse().map((u) => ({ id: u.summary.id, name: u.summary.name, open: true, lines: u.members.map((m) => ({ ...teamLine(m), ...(s.members.some((o) => sameLine(o, m)) ? { counts: { role: s.members.find((o) => sameLine(o, m))!.role, project_id: s.summary.id, project_name: s.summary.name } } : {}) })) }));
    const hidden = s.hiddenAbove ? [{ open: false, lines: [] }] : [];
    return HttpResponse.json({ own: s.members.map(teamLine), above: [...up, ...hidden], people: peopleOf(s).length, you: headerOf(s).you });
  }),
  http.post(`${PORTAL}/projects/:id/members/preview`, async ({ params, request }) => {
    const s = get(params.id);
    if (!s) return noProject();
    const { set = [], remove = [] } = (await request.json()) as { set?: Partial<ProjectMember>[]; remove?: Partial<ProjectMember>[] };
    const [now, then] = [peopleOf(s), peopleOf({ ...s, members: teamAfter(s, set, remove) })];
    const roleIn = (list: typeof now, email: string) => list.find((p) => p.email === email)?.role ?? "";
    const shifts = now.filter((p) => roleIn(then, p.email) !== p.role).map((p) => ({ email: p.email, name: p.name, now: { role: p.role }, then: { role: roleIn(then, p.email) }, less: (RANK[roleIn(then, p.email)] ?? 0) < RANK[p.role]! }));
    return HttpResponse.json({ shifts, total: shifts.length, adds: then.filter((p) => !roleIn(now, p.email)).length, drops: shifts.filter((x) => !x.then.role).length, people: then.length, you: shifts.find((x) => x.email === ME) });
  }),
  http.post(`${PORTAL}/projects/:id/members`, async ({ params, request }) => {
    const s = get(params.id);
    if (!s) return noProject();
    const { members } = (await request.json()) as { members: Partial<ProjectMember>[] };
    const next = teamAfter(s, members, []);
    if (!next.some((m) => m.role === "lead")) return problem(400, "a project keeps at least one Lead");
    s.members = next;
    touch(s);
    return HttpResponse.json({ members: next });
  }),
  http.delete(`${PORTAL}/projects/:id/members`, ({ params, request }) => {
    const s = get(params.id);
    if (!s) return noProject();
    const q = new URL(request.url).searchParams;
    const next = teamAfter(s, [], [{ email: q.get("email") ?? undefined, persona: q.get("persona") ?? undefined }]);
    if (!next.some((m) => m.role === "lead")) return problem(400, "a project keeps at least one Lead");
    s.members = next;
    touch(s);
    return new HttpResponse(null, { status: 204 });
  }),
  http.get(`${PORTAL}/projects/:id/move-preview`, ({ params, request }) => {
    const s = get(params.id);
    if (!s) return noProject();
    const parent = new URL(request.url).searchParams.get("parent") ?? "";
    const [was, next] = [get(s.summary.parent_id ?? ""), get(parent)];
    const lines = (x?: Stored) => (x?.members ?? []).map((m) => ({ email: m.email, persona: m.persona, name: m.email && nameOf(m.email), project: x!.summary.name }));
    const moved = { ...s, summary: { ...s.summary, parent_id: parent || undefined } };
    const [now, then] = [peopleOf(s), peopleOf(moved)];
    const roleIn = (list: typeof now, email: string) => list.find((p) => p.email === email)?.role ?? "";
    const me = roleIn(now, ME) !== roleIn(then, ME) ? { email: ME, now: { role: roleIn(now, ME) }, then: { role: roleIn(then, ME) }, less: true } : undefined;
    return HttpResponse.json({ in: lines(next), out: lines(was), shifts: [], total: 0, adds: then.filter((p) => !roleIn(now, p.email)).length, drops: now.filter((p) => !roleIn(then, p.email)).length, people: then.length, you: me });
  }),
  http.put(`${PORTAL}/projects/:id/work-key`, async ({ params, request }) => {
    const s = get(params.id);
    if (!s) return noProject();
    const { key } = (await request.json()) as { key: string };
    if (key === "OPS") return problem(400, "Another project uses OPS.");
    s.key = key;
    touch(s);
    return HttpResponse.json({ key });
  }),
];
