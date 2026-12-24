import { ApiError } from "@/api/portal/client";
import { WORK_STATES, type ArchiveFilter, type ArchiveOutcome, type ArchiveSort, type BoardFilter, type Epic, type WorkChange, type WorkItem, type WorkState } from "@/api/portal/hooks/work";

// The Work tab's rules that are not drawing (#3260, #3575): what a column holds,
// where a keyboard move lands, what a move asks first, and the words a
// refused move, a due date and a history entry are shown in.

export const STATE_LABEL: Record<WorkState, string> = {
  backlog: "Backlog",
  todo: "To Do",
  blocked: "Blocked",
  closed: "Closed",
};

/** PAST_STATE_LABEL is a state work items no longer have, as their history still names it. */
const PAST_STATE_LABEL: Record<string, string> = { doing: "Doing" };

export const OUTCOME_LABEL: Record<string, string> = { done: "Done", dropped: "Dropped" };

export const EPIC_STATUS_LABEL: Record<string, string> = { open: "Open", closed: "Closed", active: "Active", archived: "Archived" };

export type Columns = Record<WorkState, WorkItem[]>;

/** columns is a board's items by state, each column in rank order, lowest first. */
export function columns(items: WorkItem[]): Columns {
  const out = Object.fromEntries(WORK_STATES.map((s) => [s, [] as WorkItem[]])) as unknown as Columns;
  for (const it of items) (out[it.state] ?? out.backlog).push(it);
  for (const s of WORK_STATES) out[s].sort((a, b) => (a.rank ?? 0) - (b.rank ?? 0));
  return out;
}

/** asks is what a move to state asks first: Blocked a reason, Closed an outcome. */
export function asks(state: WorkState): "reason" | "outcome" | null {
  if (state === "blocked") return "reason";
  if (state === "closed") return "outcome";
  return null;
}

export interface Place {
  state: WorkState;
  index: number;
}

/** placeOf is where an item stands on the board, null when it is not there. */
export function placeOf(cols: Columns, id: string): Place | null {
  for (const s of WORK_STATES) {
    const i = cols[s].findIndex((it) => it.id === id);
    if (i >= 0) return { state: s, index: i };
  }
  return null;
}

/** placed is the board with item moved to a place, for a move shown before the server answers. */
export function placed(cols: Columns, item: WorkItem, to: Place): Columns {
  const out = Object.fromEntries(WORK_STATES.map((s) => [s, cols[s].filter((it) => it.id !== item.id)])) as unknown as Columns;
  const col = out[to.state];
  col.splice(Math.max(0, Math.min(to.index, col.length)), 0, { ...item, state: to.state });
  return out;
}

const ARROW_STEP: Record<string, number> = { ArrowLeft: -1, ArrowRight: 1 };

/**
 * keyboardStep is where a picked-up item goes on an arrow key: left and right
 * to the end of the next column, up and down within its column. Null for any
 * other key or a step past the board's edge. cols holds the item where it is
 * carried.
 */
export function keyboardStep(cols: Columns, at: Place, key: string): Place | null {
  const step = ARROW_STEP[key];
  if (step !== undefined) {
    const next = WORK_STATES[WORK_STATES.indexOf(at.state) + step];
    return next ? { state: next, index: cols[next].length } : null;
  }
  if (key === "ArrowUp" && at.index > 0) return { state: at.state, index: at.index - 1 };
  if (key === "ArrowDown" && at.index < cols[at.state].length - 1) return { state: at.state, index: at.index + 1 };
  return null;
}

/** Spot is where a dropped item goes beside another, by reference: one of the two, or neither for a column's end. */
export interface Spot {
  before?: string;
  after?: string;
}

/** spotOf is the item's place in its column, cols holding it there, as the route takes it. */
export function spotOf(cols: Columns, id: string): Spot {
  const at = placeOf(cols, id);
  if (!at) return {};
  const col = cols[at.state];
  const next = col[at.index + 1];
  if (next) return { before: next.reference };
  const prev = col[at.index - 1];
  return prev ? { after: prev.reference } : {};
}

/** movedText is what a screen reader hears as a picked-up item moves. */
export function movedText(ref: string, at: Place, size: number): string {
  return `${ref} moved to ${STATE_LABEL[at.state]}, position ${at.index + 1} of ${size}.`;
}

/**
 * refusedText is why a move did not happen, in the words the board shows. A
 * 409 is a change made since the board was read, and its detail says who made
 * it and what it was.
 */
export function refusedText(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.status === 403) return "You are a Viewer of this project now, so you can read it and join discussions.";
    if (e.status === 404) return "It is no longer on this board, or you can no longer open this project.";
    if (e.message) return e.message;
  }
  return e instanceof Error && e.message ? e.message : "The board could not be changed. Try again.";
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/** dayOf is a date written YYYY-MM-DD as days since the epoch, NaN when it is not one. */
function dayOf(date: string): number {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date);
  return m ? Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])) / 86_400_000 : NaN;
}

function todayOf(now: Date): number {
  return Date.UTC(now.getFullYear(), now.getMonth(), now.getDate()) / 86_400_000;
}

/** dueText is a due date as a card shows it: Today, Tomorrow, or "Jan 6". */
export function dueText(due: string | undefined, now = new Date()): string {
  if (!due) return "";
  const d = dayOf(due);
  if (Number.isNaN(d)) return due;
  const diff = d - todayOf(now);
  if (diff === 0) return "Today";
  if (diff === 1) return "Tomorrow";
  if (diff === -1) return "Yesterday";
  const [, mm = "1", dd = "1"] = due.split("-");
  return `${MONTHS[Number(mm) - 1]} ${Number(dd)}`;
}

/** dueThisWeek reports whether a date is from today to six days on. */
export function dueThisWeek(due: string | undefined, now = new Date()): boolean {
  if (!due) return false;
  const diff = dayOf(due) - todayOf(now);
  return diff >= 0 && diff <= 6;
}

/** person is an address as a card names it: the part before the @. */
export function person(email: string | undefined): string {
  if (!email) return "";
  return email.split("@")[0] ?? email;
}

/** initials is two letters for an avatar. */
export function initials(email: string | undefined): string {
  const parts = person(email)
    .split(/[._-]+/)
    .filter(Boolean);
  const letters = parts.length > 1 ? parts[0]![0]! + parts[1]![0]! : (parts[0] ?? "?").slice(0, 2);
  return letters.toUpperCase();
}

export type DueFilter = "any" | "late" | "week";

/** WorkFilter is the board's filters as the toolbar holds them. */
export interface WorkFilter {
  epics: string[];
  assignee: string;
  due: DueFilter;
  /** allClosed shows every closed item, not only those closed in the last 14 days. */
  allClosed?: boolean;
}

export const NO_FILTER: WorkFilter = { epics: [], assignee: "", due: "any" };

/** filtering reports whether any filter is set. */
export function filtering(f: WorkFilter): boolean {
  return f.epics.length > 0 || f.assignee !== "" || f.due !== "any";
}

/** serverFilter is the part of a filter the board route answers. */
export function serverFilter(f: WorkFilter): BoardFilter {
  return {
    ...(f.epics.length === 1 && { epic: f.epics[0] }),
    ...(f.assignee && { assignee: f.assignee }),
    ...(f.due === "late" && { late: true }),
    ...(f.allClosed && { closed: "all" as const }),
  };
}

/** shown is the items a filter keeps, for what the route does not narrow itself. */
export function shown(items: WorkItem[], f: WorkFilter, now = new Date()): WorkItem[] {
  return items.filter((it) => (f.epics.length < 2 || f.epics.includes(it.epic)) && (f.due !== "week" || (it.state !== "closed" && dueThisWeek(it.due, now))));
}

/** readFilter reads the board's filters from an address's query. */
export function readFilter(search: string): WorkFilter {
  const p = new URLSearchParams(search);
  const due = p.get("due");
  return {
    epics: p.getAll("epic").filter(Boolean),
    assignee: p.get("assignee") ?? "",
    due: due === "late" || due === "week" ? due : "any",
    ...(p.get("closed") === "all" && { allClosed: true }),
  };
}

/** writeFilter is the query an address carries for a filter, "" for none. */
export function writeFilter(f: WorkFilter, view: "board" | "list"): string {
  const p = new URLSearchParams();
  if (view === "list") p.set("view", "list");
  for (const e of f.epics) p.append("epic", e);
  if (f.assignee) p.set("assignee", f.assignee);
  if (f.due !== "any") p.set("due", f.due);
  if (f.allClosed) p.set("closed", "all");
  const s = p.toString();
  return s ? `?${s}` : "";
}

const ARCHIVE_TEXT = ["q", "epic", "assignee", "closed_from", "closed_to", "archived_from", "archived_to"] as const;
const ARCHIVE_OUTCOMES: ArchiveOutcome[] = ["done", "dropped", "backlog"];
const ARCHIVE_SORTS: ArchiveSort[] = ["archived", "closed", "reference", "title"];

/** readArchive reads the archive's filters, order and page from an address's query. */
export function readArchive(search: string): ArchiveFilter {
  const p = new URLSearchParams(search);
  const out: ArchiveFilter = {};
  for (const k of ARCHIVE_TEXT) if (p.get(k)) out[k] = p.get(k)!;
  const outcome = ARCHIVE_OUTCOMES.find((o) => o === p.get("outcome"));
  const sort = ARCHIVE_SORTS.find((s) => s === p.get("sort"));
  const offset = Number(p.get("offset"));
  return { ...out, ...(outcome && { outcome }), ...(sort && { sort }), ...(p.get("order") === "asc" && { order: "asc" as const }), ...(offset > 0 && Number.isInteger(offset) && { offset }) };
}

/** writeArchive is the query an address carries for the archive. */
export function writeArchive(f: ArchiveFilter): string {
  const p = new URLSearchParams({ view: "archive" });
  for (const [k, v] of Object.entries(f)) if (v) p.set(k, String(v));
  return `?${p.toString()}`;
}

/** narrowed reports whether the archive shows less than all of it. */
export function narrowed(f: ArchiveFilter): boolean {
  return !!f.outcome || ARCHIVE_TEXT.some((k) => !!f[k]);
}

/** archivable is whether a Lead can archive an item: it is Closed or in Backlog, not work in hand. */
export function archivable(it: WorkItem): boolean {
  return (it.state === "closed" || it.state === "backlog") && !it.archived_at;
}

/** daysAgo is a UTC date some days before now, written YYYY-MM-DD. */
export function daysAgo(days: number, now = new Date()): string {
  return new Date(now.getTime() - days * 86_400_000).toISOString().slice(0, 10);
}

/** itemCount is a number of work items in words. */
export function itemCount(n: number): string {
  return `${n.toLocaleString()} ${n === 1 ? "work item" : "work items"}`;
}

/** filterSentence names the filters set, as the no-match message reads them. */
export function filterSentence(f: WorkFilter, epics: Epic[]): string {
  const parts: string[] = [];
  if (f.epics.length) parts.push(`Epic: ${f.epics.map((id) => epics.find((e) => e.id === id)?.title ?? id).join(", ")}`);
  if (f.assignee) parts.push(`Assignee: ${f.assignee === "me" ? "me" : f.assignee === "none" ? "nobody" : person(f.assignee)}`);
  if (f.due === "late") parts.push("Due: late");
  if (f.due === "week") parts.push("Due: this week");
  return parts.join(" and ");
}

/** progress is how much of a dated epic is closed, 0 to 100. */
export function progress(e: Epic): number {
  return e.counts.total ? Math.round((100 * e.counts.closed) / e.counts.total) : 0;
}

const CHANGE_WORD: Record<string, string> = {
  work_created: "created it",
  epic_created: "created it",
  work_state: "moved it",
  epic_status: "changed the status",
  work_assigned: "changed the assignee",
  epic_owner: "changed the owner",
  work_due: "changed the due date",
  epic_due: "changed the due date",
  work_moved: "moved it to another epic",
  work_archived: "archived it",
  work_restored: "restored it from the archive",
};

/** Actions that say what they did with no value before or after. */
const PLAIN_CHANGES = ["work_created", "epic_created", "work_archived", "work_restored"];

/** changeText is one history entry in words, epic ids named by their titles. */
export function changeText(c: WorkChange, epics: Epic[] = []): string {
  const verb = CHANGE_WORD[c.action] ?? "changed it";
  if (PLAIN_CHANGES.includes(c.action)) return verb;
  const name = (v: string) => {
    if (!v) return "none";
    if (c.action === "work_moved") return epics.find((e) => e.id === v)?.title ?? "an epic you cannot see";
    return STATE_LABEL[v as WorkState] ?? PAST_STATE_LABEL[v] ?? EPIC_STATUS_LABEL[v] ?? v;
  };
  if (c.action === "work_moved") return `moved it from ${name(c.from)} to ${name(c.to)}`;
  return `${verb} from ${name(c.from)} to ${name(c.to)}`;
}
