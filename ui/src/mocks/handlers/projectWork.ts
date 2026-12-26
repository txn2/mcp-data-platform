import { http, HttpResponse } from "msw";

import type { Board, WorkItem, WorkPatch } from "@/api/portal/hooks/work";
import { isAnalyst, ME, roleOf, store } from "../data/projectStore";
import { addEpic, addItem, ago, day, dropWork, epics, epicView, findEpic, findItem, items, itemView, live, patchEpic, patchItem, setArchived, type StoredEpic, type StoredItem } from "../data/workStore";
import { mockList, type MockList } from "../serverList";
import { nameOf, noProject, problem } from "./projectLists";
import { mockUndo } from "./shared";

// A project's epics and work items (#3259, #3260), its archive (#3575) and the
// reader's own work (#3261), as internal/project/workitem answers them.

const PORTAL = "/api/v1/portal";
const P = `${PORTAL}/projects/:id`;

const missing = () => problem(404, "no such epic or work item");
const project = (params: Record<string, unknown>) => store.get(String(params.id));
const mayWrite = (id: string) => { const s = store.get(id); return Boolean(s && roleOf(s) !== "viewer"); };
const mayArchive = (id: string) => { const s = store.get(id); return Boolean(s && roleOf(s) === "lead"); };
const readOnly = () => problem(403, "You only read this project. Ask a Lead to make you a Member.");

/** The caller, whose address an analyst shares with the administrator in the mock portal. */
const meets = (address: string, wanted: string) => address === wanted || (wanted === "me" && address === ME);

function stale(x: { version: number; updated_at: string }, base?: number) {
  if (base === undefined || base === x.version) return undefined;
  return problem(409, "The item has changed since you opened the board: marcus.johnson@example.com edited it.", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: "marcus.johnson@example.com", changed_at: x.updated_at });
}

const dueIn = (x: WorkItem): string[] => {
  if (!x.due) return ["none"];
  if (x.state === "closed") return [];
  return [...(x.late ? ["late"] : []), ...(x.due === day(0) ? ["today"] : []), ...(!x.late && x.due <= day(6) ? ["7d"] : []), ...(!x.late && x.due <= day(29) ? ["30d"] : [])];
};

const text = (of: (x: WorkItem) => string) => (a: WorkItem, b: WorkItem) => of(a).localeCompare(of(b));

const list = (asked: URLSearchParams, archive: boolean): MockList<WorkItem> => ({
  text: (x) => [x.reference, x.title, x.text, x.project_name, x.epic_title],
  filters: {
    epic: (x) => [x.epic],
    person: (x) => [x.assignee ?? "", ...(asked.getAll("f.person").includes("me") && meets(x.assignee ?? "", "me") ? ["me"] : [])],
    state: (x) => [x.state],
    due: dueIn,
    outcome: (x) => [x.outcome ?? x.state],
    project: (x) => [x.project],
  },
  times: { closed: (x) => (x.state === "closed" ? x.state_at : undefined), ...(archive ? { archived: (x) => x.archived_at } : {}) },
  sorts: {
    due: text((x) => x.due ?? "9999"), title: text((x) => x.title), reference: (a, b) => a.number - b.number, person: text((x) => (x.assignee ? (nameOf(x.assignee) ?? "") : "~")),
    state: text((x) => x.state), epic: text((x) => x.epic_title), project: text((x) => x.project_name), closed: text((x) => x.state_at), changed: text((x) => x.updated_at), archived: text((x) => x.archived_at ?? ""),
  },
  order: archive ? (a, b) => (b.archived_at ?? "").localeCompare(a.archived_at ?? "") : (a, b) => a.rank - b.rank,
  labels: {
    epic: (v) => epics.find((e) => e.id === v)?.title ?? v,
    person: (v) => (v ? (nameOf(v) ?? v) : v),
    project: (v) => store.get(v)?.summary.name ?? v,
  },
});

const projectsOf = (rows: WorkItem[]) => Object.fromEntries([...new Set(rows.map((x) => x.project))].map((id) => [id, { name: store.get(id)?.summary.name, status: store.get(id)?.summary.status, can_write: mayWrite(id), can_archive: mayArchive(id) }]));

/** 14d is one more span than other lists have. */
function withSpan(request: Request): Request {
  const url = new URL(request.url);
  const spans = url.searchParams.getAll("f.closed").map((v) => (v === "14d" ? `${day(-14)}..${day(0)}` : v));
  url.searchParams.delete("f.closed");
  for (const v of spans) url.searchParams.append("f.closed", v);
  return new Request(url);
}

function mark(id: string, refs: string[], archive: boolean) {
  const done: StoredItem[] = [];
  const refused: { ref: string; reason: string }[] = [];
  for (const ref of refs) {
    const x = findItem(id, ref);
    const why = !x ? `No work item ${ref}` : archive && (x.state === "todo" || x.state === "blocked") ? `${itemView(x).reference} is still work in hand: close it or move it to Backlog, then archive it` : "";
    if (!x || why) refused.push({ ref, reason: why });
    else done.push(setArchived(x, archive));
  }
  return { items: done.map((x) => itemView(x)), refused, ...(done.length > 0 ? { undo: mockUndo(() => done.forEach((x) => setArchived(x, !archive))) } : {}) };
}

const closedBefore = (id: string, date: string) => live(id).filter((x) => x.state === "closed" && x.state_at.slice(0, 10) < date);

const viewOf = (it?: StoredItem, e?: StoredEpic) => (it ? { work_item: itemView(it, true) } : { epic: epicView(e!, true) });

export const projectWorkHandlers = [
  // The text of a work item is kept as a page is, with its versions. Any other page is answered elsewhere.
  http.get(`${PORTAL}/knowledge-pages/:id/versions/:version`, ({ params }) => {
    const x = items.find((i) => i.id === params.id);
    const said = x?.versions[Number(params.version) - 1];
    if (!x) return undefined;
    return said ? HttpResponse.json({ version: Number(params.version), title: said.title, body: said.text }) : missing();
  }),
  http.get(`${PORTAL}/work/list`, ({ request }) => {
    const rows = live().filter((x) => !isAnalyst() || x.project !== "prj_signs").map((x) => itemView(x));
    return mockList(withSpan(request), rows, list(new URL(request.url).searchParams, false), { projects: projectsOf(rows) });
  }),
  http.get(`${P}/work/list`, ({ params, request }) => {
    const s = project(params);
    if (!s) return noProject();
    const url = new URL(request.url);
    const archive = url.searchParams.get("archived") === "true";
    url.searchParams.delete("archived");
    const rows = items.filter((x) => x.project === params.id && Boolean(x.archived_at) === archive).map((x) => itemView(x));
    return mockList(withSpan(new Request(url)), rows, list(url.searchParams, archive), { projects: projectsOf(rows) });
  }),
  http.get(`${P}/work`, ({ params, request }) => {
    const s = project(params);
    if (!s) return noProject();
    const all = live(s.summary.id);
    const old = all.filter((x) => x.state === "closed" && x.state_at < ago(14 * 1440));
    const whole = new URL(request.url).searchParams.get("closed") === "all";
    const board: Board = {
      project: s.summary.id, key: s.key, can_write: mayWrite(s.summary.id), can_archive: mayArchive(s.summary.id), epics: epics.filter((e) => e.project === s.summary.id).map((e) => epicView(e)),
      items: all.filter((x) => whole || !old.includes(x)).sort((a, b) => a.rank - b.rank).map((x) => itemView(x)), poll_seconds: 15, closed_hidden: whole ? 0 : old.length, hidden: 0,
    };
    return HttpResponse.json(board);
  }),
  http.post(`${P}/work`, async ({ params, request }) => {
    const s = project(params);
    if (!s) return noProject();
    if (!mayWrite(s.summary.id)) return readOnly();
    const x = addItem(s.summary.id, (await request.json()) as { title: string });
    return HttpResponse.json({ ...itemView(x, true), undo: mockUndo(() => dropWork(x.id)) }, { status: 201 });
  }),
  http.post(`${P}/work/bulk`, async ({ params, request }) => {
    const { action, ids, args } = (await request.json()) as { action: string; ids: string[]; args: WorkPatch };
    const skipped: { id: string; reason: string }[] = [];
    const applied = ids.filter((id) => {
      const x = findItem(String(params.id), id);
      const why = x ? patchItem(x, args) : "not found or no access";
      if (why) skipped.push({ id, reason: why });
      return !why;
    });
    return HttpResponse.json({ action, requested: ids.length, applied, skipped });
  }),
  http.get(`${P}/work/:ref`, ({ params }) => {
    if (!project(params)) return noProject();
    const [it, e] = [findItem(String(params.id), String(params.ref)), findEpic(String(params.id), String(params.ref))];
    return it || e ? HttpResponse.json(viewOf(it, e)) : missing();
  }),
  http.get(`${PORTAL}/work/:ref`, ({ params }) => {
    const [it, e] = [findItem(undefined, String(params.ref)), findEpic(undefined, String(params.ref))];
    return it || e ? HttpResponse.json(viewOf(it, e)) : missing();
  }),
  http.patch(`${P}/work/:ref`, async ({ params, request }) => {
    const id = String(params.id);
    if (!store.has(id)) return noProject();
    if (!mayWrite(id)) return readOnly();
    const patch = (await request.json()) as WorkPatch;
    const [it, e] = [findItem(id, String(params.ref)), findEpic(id, String(params.ref))];
    const x = it ?? e;
    if (!x) return missing();
    const late = stale(x, patch.base_version);
    if (late) return late;
    if (it) {
      const why = patchItem(it, patch);
      return why ? problem(400, why) : HttpResponse.json(viewOf(it));
    }
    const { refused, moved } = patchEpic(e!, patch);
    return refused ? problem(409, refused) : HttpResponse.json({ epic: { ...epicView(e!, true), ...(moved ? { moved } : {}) } });
  }),
  http.get(`${P}/epics`, ({ params, request }) => {
    if (!project(params)) return noProject();
    const open = new URL(request.url).searchParams.get("open") === "true";
    return HttpResponse.json({ epics: epics.filter((e) => e.project === params.id && (!open || e.status === "open" || e.status === "active")).map((e) => epicView(e)) });
  }),
  http.post(`${P}/epics`, async ({ params, request }) => {
    const id = String(params.id);
    if (!store.has(id)) return noProject();
    if (!mayWrite(id)) return readOnly();
    const body = (await request.json()) as { title: string; ongoing?: boolean; due?: string };
    if (body.ongoing && body.due) return problem(400, "an ongoing epic has no due date");
    const e = addEpic(id, body);
    return HttpResponse.json({ ...epicView(e, true), undo: mockUndo(() => dropWork(e.id)) }, { status: 201 });
  }),
  http.post(`${P}/work-archive`, async ({ params, request }) => (project(params) ? HttpResponse.json(mark(String(params.id), ((await request.json()) as { refs: string[] }).refs, true)) : noProject())),
  http.post(`${P}/work-restore`, async ({ params, request }) => (project(params) ? HttpResponse.json(mark(String(params.id), ((await request.json()) as { refs: string[] }).refs, false)) : noProject())),
  http.get(`${P}/work-archive/closed-before`, ({ params, request }) => {
    const date = new URL(request.url).searchParams.get("date") ?? "";
    return HttpResponse.json({ closed_before: date, count: closedBefore(String(params.id), date).length, archived: false });
  }),
  http.post(`${P}/work-archive/closed-before`, async ({ params, request }) => {
    const { date, count } = (await request.json()) as { date: string; count: number };
    const found = closedBefore(String(params.id), date);
    if (found.length !== count) return problem(409, `${found.length} work items are closed before that day now, not ${count}. Nothing was archived.`);
    const { undo } = mark(String(params.id), found.map((x) => x.id), true);
    return HttpResponse.json({ closed_before: date, count: found.length, archived: true, undo });
  }),
  http.get(`${PORTAL}/my-work/count`, () => {
    const mine = live().filter((x) => x.assignee === ME && x.state !== "closed").map((x) => itemView(x));
    return HttpResponse.json({ open: mine.length, late: mine.filter((x) => x.late).length, due: mine.filter((x) => x.late || x.due === day(0)).length });
  }),
];
