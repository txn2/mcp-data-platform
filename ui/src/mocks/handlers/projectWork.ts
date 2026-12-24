import { http, HttpResponse } from "msw";
import type { ArchivePage, ArchiveResult, Board, Clearing, Epic, MyWork, WorkItem, WorkPatch, WorkState } from "@/api/portal/hooks/work";

// A project's epics and work items (#3259, #3260) and the caller's own work
// (#3261), as internal/project/workitem answers them. The website project has
// a board; any other answers 404, as a project the caller cannot open does.
//   GET/POST /portal/projects/:id/work, GET/PATCH /portal/projects/:id/work/:ref,
//   GET/POST /portal/projects/:id/epics, GET /portal/my-work,
//   GET/POST /portal/projects/:id/work-archive, POST .../work-restore,
//   GET/POST .../work-archive/closed-before (#3575)

const PORTAL = "/api/v1/portal";
const PROJECT = "prj_web";
const NAME = "Northwind website";
const ME = "admin@example.com";
const DANA = "dana@example.com";

/** day is a date some days from today, as a due date is written. */
function day(offset: number): string {
  const d = new Date();
  d.setDate(d.getDate() + offset);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

const counts = { total: 0, open: 0, closed: 0, closed_lately: 0, late: 0, blocked: 0 };
const epic = (id: string, number: number, title: string, perpetual: boolean, more: Partial<Epic> = {}): Epic => ({
  id,
  reference: `WEB-${number}`,
  number,
  project: PROJECT,
  project_name: NAME,
  title,
  version: 1,
  owner: ME,
  perpetual,
  status: perpetual ? "active" : "open",
  late: false,
  counts,
  at_risk: [],
  created_by: ME,
  created_at: "2026-12-01T09:00:00Z",
  updated_at: "2026-12-01T09:00:00Z",
  ...more,
});

const EPICS: Epic[] = [
  epic("kp_ep_ongoing", 1, "Ongoing work", true, { text: "Anything that does not fit an epic goes here." }),
  epic("kp_ep_booking", 2, "Booking launch", false, { due: day(24), text: "Customers book a session in three taps." }),
];

let next = 20;
const item = (title: string, state: WorkState, epicId: string, more: Partial<WorkItem> = {}): WorkItem => {
  const e = EPICS.find((x) => x.id === epicId)!;
  const number = ++next;
  return {
    id: `kp_wi_${number}`,
    reference: `WEB-${number}`,
    number,
    project: PROJECT,
    project_name: NAME,
    epic: e.id,
    epic_reference: e.reference,
    epic_title: e.title,
    title,
    version: 1,
    state,
    rank: number,
    late: false,
    state_at: "2026-12-20T09:00:00Z",
    created_by: DANA,
    created_at: "2026-12-10T09:00:00Z",
    updated_at: "2026-12-20T09:00:00Z",
    ...more,
  };
};

const ITEMS: WorkItem[] = [
  item("Booking form in Spanish", "backlog", "kp_ep_booking", { assignee: DANA }),
  item("Export bookings as CSV", "backlog", "kp_ep_booking", { due: day(20) }),
  item("Pick which locations take bookings", "todo", "kp_ep_booking", { assignee: ME, due: day(3) }),
  item("Rate the session, 1 to 5", "todo", "kp_ep_booking", { assignee: DANA, due: day(12) }),
  item("Fix the footer links", "todo", "kp_ep_ongoing", { assignee: ME, due: day(0) }),
  item("Confirmation text opens the booking", "todo", "kp_ep_booking", { assignee: ME, due: day(-3), late: true }),
  item("Booking thank-you page", "todo", "kp_ep_booking", { assignee: DANA, due: day(6) }),
  item("Send reminders in batches", "blocked", "kp_ep_booking", { assignee: DANA, blocked_reason: "Waiting on the SMS provider to raise our rate limit" }),
  item("Booking page on phone", "closed", "kp_ep_booking", { assignee: DANA, outcome: "done" }),
  item("Paper confirmation fallback", "closed", "kp_ep_ongoing", { outcome: "dropped" }),
  item("Old booking form", "closed", "kp_ep_booking", { assignee: DANA, outcome: "done", state_at: "2026-10-12T09:00:00Z", archived_at: "2026-12-01T09:00:00Z", archived_by: ME }),
  item("Fax confirmations", "backlog", "kp_ep_ongoing", { archived_at: "2026-12-02T09:00:00Z", archived_by: ME }),
];

/** live is the work items not in the archive. */
const live = () => ITEMS.filter((it) => !it.archived_at);

function counted(e: Epic): Epic {
  // A closed item still counts in its epic once archived; one archived from Backlog does not.
  const mine = ITEMS.filter((it) => it.epic === e.id && (!it.archived_at || it.state === "closed"));
  const closed = mine.filter((it) => it.state === "closed").length;
  return {
    ...e,
    counts: {
      total: mine.length,
      open: mine.length - closed,
      closed,
      closed_lately: closed,
      late: mine.filter((it) => it.late).length,
      blocked: mine.filter((it) => it.state === "blocked").length,
    },
  };
}

function find(ref: string): { epic?: Epic; work_item?: WorkItem } | null {
  const it = ITEMS.find((x) => x.reference === ref || x.id === ref);
  if (it) return { work_item: { ...it, history: [{ action: "work_created", actor: it.created_by, agent: false, from: "", to: "", at: it.created_at }] } };
  const e = EPICS.find((x) => x.reference === ref || x.id === ref);
  return e ? { epic: counted(e) } : null;
}

const missing = () => HttpResponse.json({ detail: "no such epic or work item" }, { status: 404 });
const noProject = () => HttpResponse.json({ detail: "no such project" }, { status: 404 });

/** rankBeside is a rank just before or after another item, as the route places one. */
function rankBeside(ref: string, before: boolean): number | undefined {
  const x = ITEMS.find((i) => i.reference === ref || i.id === ref);
  return x ? x.rank + (before ? -0.5 : 0.5) : undefined;
}

function change(ref: string, p: WorkPatch) {
  const it = ITEMS.find((x) => x.reference === ref || x.id === ref);
  if (!it) return null;
  if (it.archived_at) return { stale: `${it.reference} is archived. Restore it first.` };
  if (p.base_version !== undefined && p.base_version !== it.version) return { stale: `It changed since you opened the board: ${it.created_by} changed it.` };
  if (p.state === "blocked" && !p.blocked_reason && !p.blocked_by) return "a blocked work item says why: give blocked_reason or blocked_by";
  if (p.state === "closed" && !p.outcome) return "a closed work item says how it ended: give outcome done or dropped";
  const { base_version: _, before, after, ...values } = p;
  Object.assign(it, values, p.epic ? { epic: p.epic, epic_title: EPICS.find((e) => e.id === p.epic)?.title ?? it.epic_title } : {});
  const rank = before ? rankBeside(before, true) : after ? rankBeside(after, false) : undefined;
  if (rank !== undefined) it.rank = rank;
  it.version += 1;
  return { work_item: it };
}

/** archived is the archive as its route filters, orders and pages it. */
function archived(q: URLSearchParams): ArchivePage {
  const text = (q.get("q") ?? "").toLowerCase();
  const outcome = q.get("outcome");
  const items = ITEMS.filter((it) => it.archived_at)
    .filter((it) => !text || `${it.reference} ${it.title}`.toLowerCase().includes(text))
    .filter((it) => !q.get("epic") || it.epic === q.get("epic"))
    .filter((it) => !outcome || (it.outcome ?? it.state) === outcome)
    .sort((a, b) => (b.archived_at ?? "").localeCompare(a.archived_at ?? ""));
  if (q.get("order") === "asc") items.reverse();
  const offset = Number(q.get("offset") ?? 0);
  return { items: items.slice(offset, offset + 50), total: items.length, limit: 50, offset, can_archive: true };
}

/** mark archives or restores the items named, each refused with why when it cannot be. */
function mark(refs: string[], to: "archive" | "restore"): ArchiveResult {
  const out: ArchiveResult = { items: [], refused: [] };
  for (const ref of refs) {
    const it = ITEMS.find((x) => x.reference === ref || x.id === ref);
    const reason = !it ? `No epic or work item ${ref}` : to === "restore" ? (it.archived_at ? "" : `${ref} is not archived`) : it.state === "todo" || it.state === "blocked" ? `${ref} is still work in hand: close it or move it to Backlog, then archive it` : "";
    if (!it || reason) {
      out.refused.push({ ref, reason });
      continue;
    }
    Object.assign(it, to === "archive" ? { archived_at: new Date().toISOString(), archived_by: ME } : { archived_at: undefined, archived_by: undefined });
    out.items.push(it);
  }
  return out;
}

const closedBefore = (date: string) => live().filter((it) => it.state === "closed" && it.state_at.slice(0, 10) < date);

export const projectWorkHandlers = [
  http.get(`${PORTAL}/projects/:id/work-archive`, ({ params, request }) => (params.id === PROJECT ? HttpResponse.json(archived(new URL(request.url).searchParams)) : noProject())),
  http.post(`${PORTAL}/projects/:id/work-archive`, async ({ params, request }) =>
    params.id === PROJECT ? HttpResponse.json(mark(((await request.json()) as { refs: string[] }).refs, "archive")) : noProject(),
  ),
  http.post(`${PORTAL}/projects/:id/work-restore`, async ({ params, request }) =>
    params.id === PROJECT ? HttpResponse.json(mark(((await request.json()) as { refs: string[] }).refs, "restore")) : noProject(),
  ),
  http.get(`${PORTAL}/projects/:id/work-archive/closed-before`, ({ params, request }) => {
    if (params.id !== PROJECT) return noProject();
    const date = new URL(request.url).searchParams.get("date") ?? "";
    return HttpResponse.json({ closed_before: date, count: closedBefore(date).length, archived: false } satisfies Clearing);
  }),
  http.post(`${PORTAL}/projects/:id/work-archive/closed-before`, async ({ params, request }) => {
    if (params.id !== PROJECT) return noProject();
    const { date } = (await request.json()) as { date: string };
    const { items } = mark(
      closedBefore(date).map((it) => it.reference),
      "archive",
    );
    return HttpResponse.json({ closed_before: date, count: items.length, archived: true } satisfies Clearing);
  }),
  http.get(`${PORTAL}/projects/:id/work`, ({ params, request }) => {
    if (params.id !== PROJECT) return noProject();
    const q = new URL(request.url).searchParams;
    const items = live().filter((it) => !q.get("epic") || it.epic === q.get("epic")).filter((it) => q.get("late") !== "true" || it.late);
    const board: Board = { project: PROJECT, key: "WEB", can_write: true, can_archive: true, epics: EPICS.map(counted), items, poll_seconds: 15, closed_hidden: 0, hidden: live().length - items.length };
    return HttpResponse.json(board);
  }),
  http.post(`${PORTAL}/projects/:id/work`, async ({ params, request }) => {
    if (params.id !== PROJECT) return noProject();
    const body = (await request.json()) as { title: string; epic?: string; assignee?: string; due?: string };
    const it = item(body.title, "backlog", body.epic ?? "kp_ep_ongoing", { assignee: body.assignee, due: body.due });
    ITEMS.push(it);
    return HttpResponse.json(it, { status: 201 });
  }),
  http.get(`${PORTAL}/projects/:id/work/:ref`, ({ params }) => {
    if (params.id !== PROJECT) return noProject();
    return find(String(params.ref)) ? HttpResponse.json(find(String(params.ref))) : missing();
  }),
  http.patch(`${PORTAL}/projects/:id/work/:ref`, async ({ params, request }) => {
    if (params.id !== PROJECT) return noProject();
    const out = change(String(params.ref), (await request.json()) as WorkPatch);
    if (out === null) return missing();
    if (typeof out === "string") return HttpResponse.json({ detail: out }, { status: 400 });
    return "stale" in out ? HttpResponse.json({ detail: out.stale }, { status: 409 }) : HttpResponse.json(out);
  }),
  http.get(`${PORTAL}/projects/:id/epics`, ({ params }) => (params.id === PROJECT ? HttpResponse.json({ epics: EPICS.map(counted) }) : noProject())),
  http.post(`${PORTAL}/projects/:id/epics`, async ({ params, request }) => {
    if (params.id !== PROJECT) return noProject();
    const body = (await request.json()) as { title: string; owner?: string; due?: string; ongoing?: boolean };
    if (body.ongoing && body.due) return HttpResponse.json({ detail: "an ongoing epic has no due date" }, { status: 400 });
    const e = epic(`kp_ep_${++next}`, next, body.title, !!body.ongoing, { owner: body.owner || ME, due: body.due });
    EPICS.push(e);
    return HttpResponse.json(counted(e), { status: 201 });
  }),
  http.get(`${PORTAL}/my-work/count`, () => {
    const mine = live().filter((it) => it.assignee === ME && it.state !== "closed");
    return HttpResponse.json({
      open: mine.length,
      late: mine.filter((it) => it.late).length,
      due: mine.filter((it) => it.late || it.due === day(0)).length,
    });
  }),
  http.get(`${PORTAL}/my-work`, () => {
    const mine = live().filter((it) => it.assignee === ME && it.state !== "closed");
    const late = mine.filter((it) => it.late);
    const week = mine.filter((it) => !it.late && it.due && it.due <= day(6));
    const later = (state: WorkState) => mine.filter((it) => !late.includes(it) && !week.includes(it) && it.state === state);
    return HttpResponse.json({
      count: mine.length,
      late: late.length,
      due: late.length + mine.filter((it) => it.due === day(0)).length,
      groups: [
        { key: "late", label: "Late", items: late },
        { key: "due_this_week", label: "Due this week", items: week },
        { key: "blocked", label: "Blocked", items: later("blocked") },
        { key: "todo", label: "To Do", items: later("todo") },
        { key: "backlog", label: "Backlog", items: later("backlog") },
      ],
    } satisfies MyWork);
  }),
];
