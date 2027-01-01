import type { WorkState } from "@/api/portal/hooks/work";
import { readTerms, writeTerms } from "@/components/attributes/termList";
import { EMPTY_LIST, fromAddress, toAddress, type ListState } from "@/lib/list";
import { STATES } from "../projects/work/workWords";

// What the Work page shows, as its address holds it (#3709): the part in the
// hash, and what it is narrowed to, grouped by and ordered by in the query.

export type WorkPart = "my-work" | "summary" | "all-work" | "my-entries" | "reports";

/** The parts of the page, as its tabs name them. */
export const WORK_PARTS: { id: WorkPart; label: string; /** Only where something can be logged (#3712). */ logs?: boolean; /** What it shows is its own in the address. */ own?: boolean }[] = [
  { id: "my-work", label: "My work" },
  { id: "summary", label: "Summary" },
  { id: "all-work", label: "All work" },
  { id: "my-entries", label: "My entries", logs: true, own: true },
  { id: "reports", label: "Reports", own: true },
];
export const isOwn = (part: WorkPart) => WORK_PARTS.some((p) => p.id === part && p.own);

export type Grouping = "due" | "person" | "project" | "state" | "none";

/** What a list can be grouped by. `parts` is where, when that is not everywhere. */
export const GROUPINGS: { value: Grouping; label: string; parts?: WorkPart[] }[] = [
  { value: "due", label: "Group by due date" },
  { value: "person", label: "Group by person", parts: ["all-work"] },
  { value: "project", label: "Group by project" },
  { value: "state", label: "Group by status" },
  { value: "none", label: "No grouping" },
];
const GROUPED_AT_FIRST: Record<WorkPart, Grouping> = { "my-work": "due", summary: "none", "all-work": "person", "my-entries": "none", reports: "none" };

/** The due dates a list can be narrowed to, each with the values of the filter it stands for. */
export const DUES: { value: string; label: string; is: string[]; /** An address asks for it, and the filter does not offer it. */ linked?: boolean }[] = [
  { value: "late", label: "Overdue", is: ["late"] },
  { value: "now", label: "Overdue or due today", is: ["late", "today"] },
  { value: "7d", label: "Next 7 days", is: ["7d"] },
  { value: "none", label: "No due date", is: ["none"] },
  { value: "undated", label: "No dates", is: ["undated"], linked: true },
];

export const PERIODS = [7, 14, 30, 90];
const PERIOD = 14;

/** What a list shows until something else is chosen. */
export const OPEN_STATES: WorkState[] = ["backlog", "todo", "blocked"];

export interface WorkLook {
  part: WorkPart;
  /** The search, the filters, the order and the page. No state chosen means the open ones. */
  list: ListState;
  group: Grouping;
  /** How many days back closed work is shown and counted. */
  days: number;
  /** What the summary has a row for. */
  by: "person" | "project";
}

const sameSet = (a: string[], b: string[]) => a.length === b.length && a.every((v) => b.includes(v));

export const groupingsOf = (part: WorkPart) => GROUPINGS.filter((g) => !g.parts || g.parts.includes(part));
export const dueOf = (list: ListState) => DUES.find((d) => sameSet(d.is, list.filters.due ?? []))?.value ?? "";
export const statesOf = (list: ListState): WorkState[] => {
  const chosen = STATES.map((s) => s.id).filter((s) => list.filters.state?.includes(s));
  return chosen.length > 0 ? chosen : OPEN_STATES;
};

/** Reads the address. What it says that the page does not have is passed over. */
export function readLook(path: string): WorkLook {
  const url = new URL(readTerms(path), "http://portal");
  const q = url.searchParams;
  const part = WORK_PARTS.find((p) => `#${p.id}` === url.hash)?.id ?? "my-work";
  const list = fromAddress(url.search);
  if (!dueOf(list)) delete list.filters.due;
  const days = Number(q.get("days"));
  return {
    part,
    list,
    group: groupingsOf(part).find((g) => g.value === q.get("group"))?.value ?? GROUPED_AT_FIRST[part],
    days: PERIODS.includes(days) ? days : PERIOD,
    by: q.get("by") === "project" ? "project" : "person",
  };
}

/** The address of a look. What it is without being said is left out. */
export function toLook({ part, list, group, days, by }: WorkLook): string {
  if (isOwn(part)) return `/work#${part}`;
  const own = new URLSearchParams();
  if (part !== "summary" && group !== GROUPED_AT_FIRST[part]) own.set("group", group);
  if (days !== PERIOD) own.set("days", String(days));
  if (part === "summary" && by !== "person") own.set("by", by);
  const state = list.filters.state ?? [];
  const filters = sameSet(state, OPEN_STATES) ? { ...list.filters, state: [] } : list.filters;
  return writeTerms(`/work${toAddress({ ...list, filters }, own.toString())}#${part}`);
}

/** The open work of these projects that has no dates (#3594). */
export const toUndated = (projects: string[]): string =>
  toLook({ part: "all-work", list: { ...EMPTY_LIST, filters: { project: projects, due: ["undated"] } }, group: "project", days: PERIOD, by: "person" });

/** Another part starts without filters. The days stay as they were chosen. */
export const openPart = (look: WorkLook, part: WorkPart): WorkLook => ({ ...look, part, list: EMPTY_LIST, group: GROUPED_AT_FIRST[part] });

/** Whether anything is chosen that a list does not start with. */
export const isChosen = ({ part, list }: WorkLook) =>
  list.q.trim() !== "" || Object.entries(list.filters).some(([key, v]) => v.length > 0 && !(key === "state" && (part === "summary" || sameSet(v, OPEN_STATES))));

/** The search and the filters gone, the order and the grouping kept. */
export const cleared = (look: WorkLook): WorkLook => ({ ...look, list: { ...look.list, q: "", filters: {}, page: 1 } });

/** The filters with one of them changed, from the first page. */
export const withFilter = (list: ListState, key: string, values: string[]): ListState => ({ ...list, page: 1, filters: { ...list.filters, [key]: values } });

/** What the server is asked for a list: its search, filters and order, and beside them how it is grouped and how far back closed work goes. */
export function askOf({ part, list, group, days }: WorkLook): { state: ListState; own: string } {
  const state = statesOf(list);
  const own = new URLSearchParams();
  if (group !== "none") own.set("group", group);
  if (state.includes("closed")) own.set("closed_in", `${days}d`);
  return {
    state: { ...list, filters: { ...list.filters, state, person: part === "my-work" ? ["me"] : (list.filters.person ?? []) }, sort: list.sort ?? { key: "due", dir: "asc" } },
    own: own.toString(),
  };
}

/** The same for the summary, which counts every state and is narrowed by the search and the projects. */
export function askSummary({ list, days }: WorkLook): string {
  const q = new URLSearchParams(toAddress({ ...EMPTY_LIST, q: list.q, filters: { project: list.filters.project ?? [] } }));
  q.set("closed_in", `${days}d`);
  q.set("tz", Intl.DateTimeFormat().resolvedOptions().timeZone);
  return q.toString();
}

/** What a number of the summary counts. */
export type Counted = "open" | WorkState | "late";

/** The list behind a number: of one row, or of all of them. The period, the search and the projects go along. */
export function behind(look: WorkLook, counted: Counted, key?: string): string {
  const { by, list, days } = look;
  const filters: ListState["filters"] = {
    project: list.filters.project ?? [],
    ...(key !== undefined && { [by]: [key] }),
    ...(counted === "late" && { due: ["late"] }),
    ...(counted !== "late" && counted !== "open" && { state: [counted] }),
  };
  const ofPeople = key === undefined ? "person" : "project";
  const group = by === "project" ? "state" : ofPeople;
  return toLook({ part: "all-work", list: { ...EMPTY_LIST, q: list.q, filters }, group, days, by });
}
