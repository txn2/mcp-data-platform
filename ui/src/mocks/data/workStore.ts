import type { Epic, WorkChange, WorkItem, WorkOutcome, WorkPatch, WorkState } from "@/api/portal/hooks/work";
import { MOCKUPS } from "../isMockups";
import { ago, DANA, LEE, ME, store } from "./projectStore";

// The epics and work items of the mock portal, with their versions and
// history. The website has most of them; the reporting a few of its own.

export function day(offset: number): string {
  const d = new Date();
  d.setDate(d.getDate() + offset);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

type StoredEpic = Omit<Epic, "counts" | "at_risk" | "late" | "project_name" | "reference"> & { history: WorkChange[] };
type StoredItem = Omit<WorkItem, "late" | "project_name" | "reference" | "epic_title" | "epic_reference" | "blocked_by" | "waiting"> & { blocked_on?: string; history: WorkChange[]; versions: { title: string; text: string }[] };

export let epics: StoredEpic[] = [];
export let items: StoredItem[] = [];
let next = 20;

const made = (actor: string, minutes: number, to = ""): WorkChange => ({ action: "work_created", actor, agent: false, from: "", to, at: ago(minutes) });
const change = (action: string, from: string, to: string, actor = ME, minutes = 0): WorkChange => ({ action, actor, agent: false, from, to, at: ago(minutes) });

export const newEpic = (project: string, id: string, number: number, title: string, more: Partial<StoredEpic> = {}): StoredEpic => ({
  id, number, project, title, version: 1, owner: ME, perpetual: false, status: "open", created_by: ME, created_at: ago(40_000), updated_at: ago(40_000), history: [{ ...made(ME, 40_000), action: "epic_created" }], ...more,
});

export function newItem(project: string, epic: string, title: string, state: WorkState, more: Partial<StoredItem> = {}): StoredItem {
  const number = ++next;
  return {
    id: `kp_wi_${number}`, number, project, epic, title, version: 1, state, rank: number, state_at: ago(5_000),
    created_by: DANA, created_at: ago(20_000), updated_at: ago(5_000), history: [made(DANA, 20_000, "backlog")], versions: [{ title, text: more.text ?? "" }], ...more,
  };
}

const PLACES = "Three of the seven locations have the staff for it.\n\n- [x] Ask the managers\n- [ ] Write down the opening hours\n- [ ] Choose the first one\n\nThe list of the locations is in [the plan](https://example.com/plan).";

/** With a picture of the project's Resources in it, where the made-up portal has that file (#3755). */
const SPANISH = MOCKUPS ? "The first page of the form as it is in English. Every line of it needs its Spanish words.\n\n![First page of the booking form](mcp:resource:file-booking-2)\n\n- [x] List the texts of the form\n- [ ] Write the Spanish words\n- [ ] Ask Lisa to read them" : "";

function seed() {
  next = 20;
  const web = "prj_web";
  epics = [
    newEpic(web, "kp_ep_ongoing", 1, "Ongoing work", { perpetual: true, status: "active", text: "Anything that does not fit an epic goes here." }),
    newEpic(web, "kp_ep_booking", 2, "Booking launch", { due: day(24), text: "Customers book a session in **three taps**.\n\nIt is done when the form works on a phone, in two languages, and somebody answers the messages it sends." }),
    newEpic(web, "kp_ep_photos", 3, "New photos", { due: day(40), owner: DANA }),
    newEpic(web, "kp_ep_plan", 4, "Plan the site", { due: day(-30), status: "closed", owner: LEE }),
    newEpic("prj_report", "kp_ep_rep", 1, "Ongoing work", { perpetual: true, status: "active" }),
    newEpic("prj_signs", "kp_ep_sig", 1, "Ongoing work", { perpetual: true, status: "active" }),
  ];
  const [on, book, photos] = ["kp_ep_ongoing", "kp_ep_booking", "kp_ep_photos"] as const;
  items = [
    newItem(web, book, "Booking form in Spanish", "backlog", { assignee: DANA, text: SPANISH }),
    newItem(web, book, "Export bookings as CSV", "backlog", { due: day(28) }),
    newItem(web, book, "Pick which locations take bookings", "todo", {
      assignee: ME, due: day(3), version: 3, updated_at: ago(130),
      text: PLACES,
      versions: [{ title: "Choose locations", text: "" }, { title: "Pick which locations take bookings", text: "" }, { title: "Pick which locations take bookings", text: PLACES }],
      history: [made(DANA, 20_000, "backlog"), change("work_renamed", "1", "2", DANA, 12_000), change("work_described", "2", "3", DANA, 11_990), change("work_state", "backlog", "todo", ME, 9_000), change("work_due", "", day(3), ME, 8_990), change("work_assigned", "", ME, DANA, 130)],
    }),
    newItem(web, photos, "Rate the session, 1 to 5", "todo", { assignee: DANA, due: day(12) }),
    newItem(web, on, "Fix the footer links", "todo", { assignee: ME, due: day(0) }),
    newItem(web, book, "Confirmation text opens the booking", "todo", { assignee: ME, due: day(-3) }),
    newItem(web, book, "Booking thank-you page", "todo", { assignee: "mike.davis@example.com", assignee_off_team: true, due: day(6) }),
    newItem(web, book, "Send reminders in batches", "blocked", { assignee: DANA, due: day(-1), blocked_reason: "The provider has to raise our limit first" }),
    newItem(web, on, "Print the new address on the cards", "blocked", { assignee: LEE, blocked_on: "kp_wi_25" }),
    newItem(web, book, "Booking page on a phone", "closed", { assignee: DANA, outcome: "done", state_at: ago(1_500) }),
    newItem(web, on, "Paper confirmation", "closed", { outcome: "dropped", state_at: ago(4_000) }),
    newItem(web, book, "Draw the booking form", "closed", { assignee: LEE, outcome: "done", state_at: ago(60_000) }),
    newItem(web, book, "Old booking form", "closed", { assignee: DANA, outcome: "done", state_at: ago(90_000), archived_at: ago(33_000), archived_by: ME }),
    newItem(web, on, "Fax confirmations", "backlog", { archived_at: ago(32_000), archived_by: ME }),
    newItem("prj_report", "kp_ep_rep", "Collect the numbers of the stores", "todo", { assignee: ME, due: day(5) }),
    newItem("prj_report", "kp_ep_rep", "Ask for the figures of November", "blocked", { assignee: ME, due: day(-5), blocked_reason: "Finance closes the month on Friday" }),
    newItem("prj_report", "kp_ep_rep", "Send the October pack", "closed", { assignee: ME, outcome: "done", state_at: ago(3_000) }),
    newItem("prj_signs", "kp_ep_sig", "Hang the first sign", "todo", { assignee: DANA, due: day(9) }),
  ];
}
seed();

/** What the store starts with again, for a test. */
export const resetWork = seed;

/** Adds work to a made-up project that stands in a file of its own. */
export const plant = (more: { epics: StoredEpic[]; items: StoredItem[] }) => { epics = [...epics, ...more.epics]; items = [...items, ...more.items]; };

const keyOf = (project: string) => store.get(project)?.key ?? "PRJ";
const refOf = (x: { project: string; number: number }) => `${keyOf(x.project)}-${x.number}`;
const isLate = (x: StoredItem) => x.state !== "closed" && !!x.due && x.due < day(0);

const short = (x: StoredItem) => ({ id: x.id, reference: refOf(x), title: x.title, due: x.due, state: x.state, assignee: x.assignee, ...(x.archived_at ? { archived: true } : {}) });

export function itemView(x: StoredItem, whole = false): WorkItem {
  const epic = epics.find((e) => e.id === x.epic);
  const on = items.find((i) => i.id === x.blocked_on);
  const { blocked_on: _on, versions: _versions, history, ...rest } = x;
  return {
    ...rest,
    reference: refOf(x),
    project_name: store.get(x.project)?.summary.name ?? "",
    epic_title: epic?.title ?? "",
    epic_reference: epic ? refOf(epic) : "",
    late: isLate(x),
    ...(on ? { blocked_by: short(on) } : {}),
    ...(whole ? { history, waiting: items.filter((i) => i.blocked_on === x.id && i.state === "blocked").map(short) } : {}),
  };
}

export function epicView(e: StoredEpic, whole = false): Epic {
  // A closed item still counts in its epic once archived; one archived from Backlog does not.
  const mine = items.filter((x) => x.epic === e.id && (!x.archived_at || x.state === "closed"));
  const count = (test: (x: StoredItem) => boolean) => mine.filter(test).length;
  const { history, ...rest } = e;
  return {
    ...rest,
    reference: refOf(e),
    project_name: store.get(e.project)?.summary.name ?? "",
    late: e.status === "open" && !!e.due && e.due < day(0),
    counts: { total: mine.length, open: count((x) => x.state !== "closed"), closed: count((x) => x.state === "closed"), closed_lately: count((x) => x.state === "closed" && x.state_at > ago(14 * 1440)), late: count(isLate), blocked: count((x) => x.state === "blocked") },
    at_risk: mine.filter((x) => e.due && x.state !== "closed" && x.due && x.due > e.due).map(short),
    ...(whole ? { history } : {}),
  };
}

export const live = (project?: string) => items.filter((x) => !x.archived_at && (!project || x.project === project));

export function projectWorkCounts(project: string) {
  const open = live(project).filter((x) => x.state !== "closed");
  return { open: open.length, late: open.filter(isLate).length };
}

export const findItem = (project: string | undefined, ref: string) => items.find((x) => (!project || x.project === project) && (x.id === ref || refOf(x) === ref));
export const findEpic = (project: string | undefined, ref: string) => epics.find((x) => (!project || x.project === project) && (x.id === ref || refOf(x) === ref));

export function addItem(project: string, input: { title: string; text?: string; epic?: string; assignee?: string; start?: string; due?: string }): StoredItem {
  const epic = input.epic ? findEpic(project, input.epic) : epics.find((e) => e.project === project && e.perpetual);
  const at = new Date().toISOString();
  const x = newItem(project, epic?.id ?? "", input.title, "backlog", { text: input.text, assignee: input.assignee || undefined, start: input.start || undefined, due: input.due || undefined, created_by: ME, created_at: at, updated_at: at, state_at: at, rank: Math.min(0, ...items.map((i) => i.rank)) - 1, history: [made(ME, 0, "backlog")] });
  items = [x, ...items];
  return x;
}

export function addEpic(project: string, input: { title: string; text?: string; ongoing?: boolean; owner?: string; start?: string; due?: string }): StoredEpic {
  const e = newEpic(project, `kp_ep_${++next}`, next, input.title, { text: input.text, owner: input.owner || ME, start: input.start || undefined, due: input.due || undefined, perpetual: Boolean(input.ongoing), status: input.ongoing ? "active" : "open", created_at: ago(0), history: [{ ...made(ME, 0), action: "epic_created" }] });
  epics = [...epics, e];
  return e;
}

export const dropWork = (id: string) => {
  items = items.filter((x) => x.id !== id);
  epics = epics.filter((x) => x.id !== id);
};

/** Between the two items it was put beside. */
function rankFor(project: string, state: WorkState, { before, after }: WorkPatch): number {
  const column = live(project).filter((x) => x.state === state).sort((a, b) => a.rank - b.rank);
  const at = column.findIndex((x) => x.id === findItem(project, before ?? after ?? "")?.id);
  if (at < 0) return (column[column.length - 1]?.rank ?? 0) + 1;
  const [low, high] = before ? [column[at - 1]?.rank, column[at]!.rank] : [column[at]!.rank, column[at + 1]?.rank];
  if (low === undefined) return high! - 1;
  return high === undefined ? low + 1 : (low + high) / 2;
}

const FIELDS: [keyof WorkPatch & keyof StoredItem, string][] = [["state", "work_state"], ["assignee", "work_assigned"]];

/** What a change of the dates is in the history: one entry, also when both changed. */
function datesChange(x: { start?: string; due?: string }, p: WorkPatch, of: "work" | "epic") {
  const [was, now] = [[x.start ?? "", x.due ?? ""], [p.start ?? x.start ?? "", p.due ?? x.due ?? ""]];
  const both = (v: string[]) => (v.some(Boolean) ? v.join("/") : "");
  if (was[0] !== now[0] && was[1] !== now[1]) return [change(`${of}_dates`, both(was), both(now))];
  if (was[0] !== now[0]) return [change(`${of}_start`, was[0]!, now[0]!)];
  return was[1] === now[1] ? [] : [change(`${of}_due`, was[1]!, now[1]!)];
}

/** Changes an item, or says why not. */
export function patchItem(x: StoredItem, p: WorkPatch): string | undefined {
  if (x.archived_at) return `${refOf(x)} is archived. Restore it first.`;
  if (p.state === "blocked" && !p.blocked_reason && !p.blocked_by) return "a blocked work item says why: give blocked_reason or blocked_by";
  if (p.state === "closed" && !p.outcome) return "a closed work item says how it ended: give outcome done or dropped";
  const note = (action: string, from: string, to: string) => { x.history = [...x.history, change(action, from, to)]; };
  for (const [field, action] of FIELDS) if (p[field] !== undefined && (x[field] ?? "") !== p[field]) note(action, String(x[field] ?? ""), String(p[field]));
  x.history = [...x.history, ...datesChange(x, p, "work")];
  if (p.state && p.state !== x.state) x.state_at = new Date().toISOString();
  if (p.state || p.before || p.after) x.rank = rankFor(x.project, p.state ?? x.state, p);
  if (p.state) Object.assign(x, { state: p.state, blocked_reason: undefined, blocked_on: undefined, outcome: undefined });
  if (p.blocked_reason !== undefined) x.blocked_reason = p.blocked_reason || undefined;
  if (p.blocked_by !== undefined) x.blocked_on = findItem(x.project, p.blocked_by)?.id;
  if (p.outcome) x.outcome = p.outcome as WorkOutcome;
  if (p.assignee !== undefined) Object.assign(x, { assignee: p.assignee || undefined, assignee_off_team: undefined });
  if (p.start !== undefined) x.start = p.start || undefined;
  if (p.due !== undefined) x.due = p.due || undefined;
  if (p.epic) {
    const to = findEpic(x.project, p.epic);
    if (to && to.id !== x.epic) note("work_moved", x.epic, to.id);
    x.epic = to?.id ?? x.epic;
  }
  x.version += 1;
  if (p.title !== undefined && p.title !== x.title) note("work_renamed", String(x.version - 1), String(x.version));
  if (p.text !== undefined && p.text !== (x.text ?? "")) note("work_described", String(x.version - 1), String(x.version));
  Object.assign(x, { title: p.title ?? x.title, text: p.text ?? x.text, updated_at: new Date().toISOString() });
  x.versions[x.version - 1] = { title: x.title, text: x.text ?? "" };
  return undefined;
}

export function patchEpic(e: StoredEpic, p: WorkPatch): { refused?: string; moved?: string[] } {
  const open = items.filter((x) => x.epic === e.id && x.state !== "closed" && !x.archived_at);
  const closes = p.status === "closed" || p.status === "archived";
  if (closes && p.open !== undefined && p.open !== open.length) return { refused: `${e.title} now has ${open.length} open work items, not ${p.open}. Nothing was changed.` };
  if (closes && e.perpetual && !epics.some((o) => o !== e && o.project === e.project && o.perpetual && o.status === "active")) return { refused: "a project keeps one ongoing epic" };
  const to = p.move_open_to ? findEpic(e.project, p.move_open_to) : undefined;
  if (to) for (const x of open) x.epic = to.id;
  if (p.status && p.status !== e.status) e.history = [...e.history, change("epic_status", e.status, p.status)];
  e.history = [...e.history, ...datesChange(e, p, "epic")];
  e.version += 1;
  Object.assign(e, { title: p.title ?? e.title, text: p.text ?? e.text, status: p.status ?? e.status, updated_at: new Date().toISOString() });
  if (p.owner !== undefined) e.owner = p.owner || undefined;
  if (p.start !== undefined) e.start = p.start || undefined;
  if (p.due !== undefined) e.due = p.due || undefined;
  return { moved: to ? open.map((x) => x.id) : undefined };
}

export const setArchived = (x: StoredItem, on: boolean) => Object.assign(x, on ? { archived_at: new Date().toISOString(), archived_by: ME } : { archived_at: undefined, archived_by: undefined });
export { ago };
export type { StoredEpic, StoredItem };
