import { CircleAlert, CircleCheck, CircleDashed, Circle, type LucideIcon } from "lucide-react";

import { changedSince } from "@/api/changes";
import type { Epic, WorkItem, WorkOutcome, WorkState } from "@/api/portal/hooks/work";
import { compareOrdinal } from "@/lib/sortByName";
import { plural, sayDate, sayShortDate, sayWeekdayAlone } from "@/lib/values";

// What the pages about epics and work items say in the same words, and how
// they count, order and filter.

export const TITLE_MAX = 200;
export const TEXT_MAX = 100_000;
export const REASON_MAX = 500;
export const NOTE_MAX = 2_000;

export const STATES: { id: WorkState; title: string; icon: LucideIcon; look: string }[] = [
  { id: "backlog", title: "Backlog", icon: CircleDashed, look: "text-link" },
  { id: "todo", title: "To Do", icon: Circle, look: "text-link" },
  { id: "blocked", title: "Blocked", icon: CircleAlert, look: "text-warn" },
  { id: "closed", title: "Closed", icon: CircleCheck, look: "text-link" },
];
export const stateOf = (id: WorkState | undefined) => STATES.find((s) => s.id === id) ?? STATES[0]!;

export const outcomeWord = (outcome: WorkOutcome | undefined) => (outcome === "dropped" ? "Dropped" : "Done");

const DAY = 86_400_000;

const DAY_ONLY = /^\d{4}-\d{2}-\d{2}$/;

/** A day is that day for everyone. A moment falls on the day it was where the reader is. */
const midnight = (at: string) => {
  const d = new Date(DAY_ONLY.test(at) ? `${at}T00:00:00` : at);
  return new Date(d.getFullYear(), d.getMonth(), d.getDate());
};

export const isoDay = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
export const today = () => isoDay(new Date());
export const dayFromNow = (n: number, from = new Date()) => isoDay(new Date(from.getFullYear(), from.getMonth(), from.getDate() + n));

/** "Dec 18", with the year when it is another one. */
export const sayDay = (day: string, now = new Date()): string => sayShortDate(midnight(day), now);

/** "today", "tomorrow", "yesterday", else the day. */
export function nearDay(day: string, now = new Date()): string {
  const far = Math.round((midnight(day).getTime() - midnight(isoDay(now)).getTime()) / DAY);
  return { "-1": "yesterday", "0": "today", "1": "tomorrow" }[String(far)] ?? sayDay(day, now);
}

/** The start and the due date of something as one value: "start January 4, due January 15". */
export const sayBoth = ({ start, due }: { start?: string; due?: string }) => [start && `start ${sayDay(start)}`, due && `due ${sayDay(due)}`].filter(Boolean).join(", ");

/** After the dates of something were changed. */
export function saidDates({ start, due }: { start: string; due: string }): string {
  const said = [start && `starts ${nearDay(start)}`, due && `due ${nearDay(due)}`].filter(Boolean).join(", ");
  return said ? capital(said) : "Dates removed";
}

/** "was due yesterday", "today", "Dec 28". */
export const sayDue = (x: Pick<WorkItem, "due" | "late">) => (x.due ? `${x.late ? "was due " : ""}${nearDay(x.due)}` : "");

/** "Late since Friday", "Due Monday", "Due January 8", where there is room for the whole of it. */
export function sayNext(x: Pick<WorkItem, "due" | "late">, now = new Date()): string {
  if (!x.due) return "";
  const day = midnight(x.due);
  const far = Math.round((day.getTime() - midnight(isoDay(now)).getTime()) / DAY);
  const near = Math.abs(far) < 2 ? nearDay(x.due, now) : Math.abs(far) < 7 ? sayWeekdayAlone(day) : sayDate(day, now);
  return `${x.late ? "Overdue since" : "Due"} ${near}`;
}

export const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

/** A name inside a sentence. */
export const short = (text: string, most = 60) => (text.length > most ? `${text.slice(0, most - 1)}…` : text);

/** What a blocked item waits for, on one line. */
export const sayWait = (x: WorkItem) => (x.blocked_by ? `blocked by ${x.blocked_by.reference}` : x.blocked_reason || "the blocking item was deleted");

/* What is chosen for the board and the list, as the address holds it. */

export type View = "board" | "list" | "archive";
export type DueChoice = "" | "late" | "today" | "7d" | "30d" | "none" | "undated";

export interface WorkFilter {
  q: string;
  epics: string[];
  /** Addresses, "me", or "none" for nobody. */
  people: string[];
  due: DueChoice;
  states: WorkState[];
  /** By attribute, as the server reads them: "planning.priority:is:high". */
  attributes: string[];
}

export const NO_FILTER: WorkFilter = { q: "", epics: [], people: [], due: "", states: [], attributes: [] };

export const DUE_CHOICES: { value: DueChoice; label: string }[] = [
  { value: "", label: "Any time" },
  { value: "late", label: "Overdue" },
  { value: "7d", label: "Next 7 days" },
  { value: "30d", label: "Next 30 days" },
  { value: "none", label: "No due date" },
];

/** What an address can ask for and the filter does not offer. */
const LINKED: { value: DueChoice; said: string }[] = [
  { value: "today", said: "Due: today" },
  { value: "undated", said: "No dates" },
];

const DUE_VALUES = [...DUE_CHOICES, ...LINKED].map((c) => c.value);

export const saidDue = (due: DueChoice) => LINKED.find((c) => c.value === due)?.said ?? `Due: ${DUE_CHOICES.find((c) => c.value === due)?.label.toLowerCase()}`;

const query = (location: string) => new URLSearchParams(location.split("#")[0]!.split("?")[1] ?? "");

export function readFilter(location: string): WorkFilter {
  const q = query(location);
  // A link made before says "week" for the next seven days.
  const due = (q.get("due") ?? "").replace(/^week$/, "7d");
  return {
    q: q.get("q") ?? "",
    epics: q.getAll("epic").filter(Boolean),
    people: q.getAll("assignee").filter(Boolean),
    due: DUE_VALUES.find((v) => v === due) ?? "",
    states: STATES.map((s) => s.id).filter((s) => q.getAll("state").includes(s)),
    attributes: q.getAll("attr").filter(Boolean),
  };
}

export const readView = (location: string): View => {
  const view = query(location).get("view");
  return view === "list" || view === "archive" ? view : "board";
};

export type Grouping = "epic" | "none";
export const EPIC_ORDERS = { due: "Due date", risk: "Overdue and at risk", name: "Name", finished: "Progress" } as const;
export type EpicOrder = keyof typeof EPIC_ORDERS;

/** How the list is laid out. */
export function readLook(location: string): { group: Grouping; order: EpicOrder; all: boolean; closedEpics: boolean } {
  const q = query(location);
  const order = q.get("order") ?? "";
  return { group: q.get("group") === "none" ? "none" : "epic", order: order in EPIC_ORDERS ? (order as EpicOrder) : "due", all: q.get("closed") === "all", closedEpics: q.get("epics") === "all" };
}

/** The address with these keys changed. An empty value takes a key away. */
export function withKeys(location: string, keys: Record<string, string | string[]>): string {
  const q = query(location);
  for (const [key, value] of Object.entries(keys)) {
    q.delete(key);
    for (const v of [value].flat()) if (v) q.append(key, v);
  }
  const text = q.toString();
  return location.split("#")[0]!.split("?")[0]! + (text ? `?${text}` : "");
}

export const filterKeys = (f: WorkFilter) => ({ q: f.q, epic: f.epics, assignee: f.people, due: f.due, state: f.states, attr: f.attributes });

const words = (text: string) => text.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();

const DUE_FITS: Record<Exclude<DueChoice, "">, (x: WorkItem) => boolean> = {
  late: (x) => x.late,
  today: (x) => x.due === today(),
  "7d": (x) => x.state !== "closed" && !x.late && Boolean(x.due) && x.due! <= dayFromNow(6),
  "30d": (x) => x.state !== "closed" && !x.late && Boolean(x.due) && x.due! <= dayFromNow(29),
  none: (x) => !x.due,
  undated: (x) => x.state !== "closed" && !x.start && !x.due,
};

const isFor = (x: WorkItem, person: string, me: string) => (person === "none" ? !x.assignee : (person === "me" ? me : person) === x.assignee);

const isAt = (f: WorkFilter, x: WorkItem) => (f.due === "" || DUE_FITS[f.due](x)) && (f.states.length === 0 || f.states.includes(x.state));

/** `held` is the items that fit the attributes, which the server says. Until it has, none does. */
export function fits(f: WorkFilter, me: string, held?: ReadonlySet<string>) {
  const q = words(f.q.trim());
  return (x: WorkItem) =>
    (q === "" || words(`${x.title} ${x.reference}`).includes(q)) &&
    (f.epics.length === 0 || f.epics.some((e) => e === x.epic || e === x.epic_reference)) &&
    (f.people.length === 0 || f.people.some((p) => isFor(x, p, me))) &&
    isAt(f, x) &&
    (f.attributes.length === 0 || Boolean(held?.has(x.id)));
}

export const isFiltered = (f: WorkFilter) => f.q.trim() !== "" || chosen(f);
/** Whether anything but the search narrows it. */
export const chosen = (f: WorkFilter) => f.epics.length > 0 || f.people.length > 0 || f.due !== "" || f.states.length > 0 || f.attributes.length > 0;

/* The list. */

/** What is open first, and of that what is due first. */
export const byDay = (a: WorkItem, b: WorkItem) => Number(a.state === "closed") - Number(b.state === "closed") || compareOrdinal(a.due ?? "9999", b.due ?? "9999") || a.rank - b.rank;

export const isShut = (e: Epic) => e.status === "closed" || e.status === "archived";

/** Late items are said as late, not as due after the epic too. */
export const dueAfterEnd = (e: Epic) => e.at_risk.filter((x) => !x.due || x.due >= today()).length;

const keyOf: Record<EpicOrder, (e: Epic) => string | number> = {
  due: (e) => e.due ?? "9999",
  risk: (e) => -(e.counts.late * 2 + dueAfterEnd(e)),
  name: (e) => words(e.title),
  finished: (e) => (e.perpetual ? 2 : e.counts.total > 0 ? -e.counts.closed / e.counts.total : 0),
};

export function orderEpics(epics: Epic[], order: EpicOrder): Epic[] {
  const key = keyOf[order];
  return [...epics].sort((a, b) => {
    const [x, y] = [key(a), key(b)];
    return Number(isShut(a)) - Number(isShut(b)) || (x < y ? -1 : x > y ? 1 : a.number - b.number);
  });
}

/** Why an epic may not end on its day. */
export function sayRisk(e: Epic): string {
  const after = dueAfterEnd(e);
  return [
    e.counts.late > 0 && `${plural(e.counts.late, "item")} ${e.counts.late === 1 ? "is" : "are"} overdue`,
    after > 0 && `${plural(after, "item")} ${after === 1 ? "is" : "are"} due after the epic ends`,
  ].filter(Boolean).join(". ");
}

/** Why a change was not made, for the line on the thing itself. */
export function whyRefused(error: unknown, nameOf: (email: string) => string): string {
  const since = changedSince(error);
  if (since) return `${since.by ? nameOf(since.by) : "Someone"} just changed this item. Check the latest version first.`;
  const status = (error as { status?: number } | null)?.status;
  if (status === 403) return "You no longer have permission to edit this project.";
  if (status === 404) return "The item is no longer on this board, or you no longer have access to the project.";
  return status && error instanceof Error ? error.message : "The connection was lost.";
}
