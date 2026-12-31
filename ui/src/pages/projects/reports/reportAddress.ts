import type { ReportAsked } from "@/api/portal/hooks/logReport";
import { homeZone } from "@/lib/fieldTime";
import { dayFromNow, isoDay, today } from "../work/workWords";

// What a report shows, as its address holds it (#3714): the log, the figure,
// the rows and columns, the dates and the project. A link holds the choices,
// never a figure.

export const DATES = [
  { value: "week", label: "This week" },
  { value: "month", label: "This month" },
  { value: "last", label: "Last month" },
  { value: "all", label: "All time" },
] as const;
export type Dates = (typeof DATES)[number]["value"];
const AT_FIRST: Dates = "month";

/** A report over work items in place of a logbook (#3739). No logbook has a key with an underscore. */
export const WORK_ITEMS = "work_items";

export const ITEM_STATES = [
  { value: "open", label: "Open" },
  { value: "closed", label: "Closed" },
  { value: "any", label: "Open and closed" },
] as const;
export type ItemStates = (typeof ITEM_STATES)[number]["value"];

export interface ReportLook {
  /** What is left out is the first choice there is. */
  log?: string;
  show?: string;
  rows?: string;
  columns?: string;
  dates: Dates;
  project?: string;
  currency?: string;
  /** Of work items: which. */
  states?: string;
  /** The saved report it was opened from. */
  saved?: string;
}

const KEYS = ["saved", "log", "show", "rows", "columns", "project", "currency", "states"] as const;

/** The parts of an address: "/work", its search and "#reports". */
function split(location: string): [route: string, query: URLSearchParams, hash: string] {
  const { pathname, search, hash } = new URL(location, "http://portal");
  return [pathname, new URLSearchParams(search), hash];
}

export function readReport(location: string): ReportLook {
  const [, q] = split(location);
  const set = KEYS.flatMap((k) => (q.get(k) ? [[k, q.get(k)]] : []));
  const known = set.filter(([k, v]) => k !== "states" || ITEM_STATES.some((s) => s.value === v));
  return { ...Object.fromEntries(known), dates: DATES.find((d) => d.value === q.get("dates"))?.value ?? AT_FIRST };
}

export function writeReport(location: string, look: ReportLook): string {
  const [route, , hash] = split(location);
  const q = new URLSearchParams();
  for (const key of KEYS) if (look[key]) q.set(key, look[key]);
  if (look.dates !== AT_FIRST) q.set("dates", look.dates);
  return `${route}${q.size > 0 ? `?${q}` : ""}${hash}`;
}

/** Which work items a report is over. Without a choice, the open ones. */
export const statesOf = (look: ReportLook): ItemStates => ITEM_STATES.find((s) => s.value === look.states)?.value ?? "open";

/** The same choices, whatever they were saved as. */
export function sameReport(a: ReportLook, b: ReportLook): boolean {
  const said = (l: ReportLook) => JSON.stringify([l.dates, l.log === WORK_ITEMS && statesOf(l), ...KEYS.filter((k) => k !== "saved" && k !== "states").map((k) => l[k] ?? "")]);
  return said(a) === said(b);
}

/** Where a saved report is opened. */
export const toReport = ({ id, look }: { id: string; look: ReportLook }) => writeReport("/work#reports", { ...look, saved: id });

/** The Monday of the week that is `weeks` from this one. */
export function mondayOf(weeks = 0, now = new Date()): string {
  return dayFromNow(weeks * 7 - ((now.getDay() + 6) % 7), now);
}

/** The days a choice of dates stands for. All time has no end. */
export function spanOf(dates: Dates, now = new Date()): { from?: string; to?: string } {
  const [year, month] = [now.getFullYear(), now.getMonth()];
  switch (dates) {
    case "week": return { from: mondayOf(0, now), to: dayFromNow(6, new Date(`${mondayOf(0, now)}T12:00:00`)) };
    case "month": return { from: isoDay(new Date(year, month, 1)), to: isoDay(new Date(year, month + 1, 0)) };
    case "last": return { from: isoDay(new Date(year, month - 1, 1)), to: isoDay(new Date(year, month, 0)) };
    default: return {};
  }
}

/** What the server is asked. `project` is the one whose page it is on. */
export function askedOf({ dates, saved: _saved, states, ...look }: ReportLook, log: string, project?: string): ReportAsked {
  return { ...look, log, project: project ?? look.project, ...spanOf(dates), ...(log === WORK_ITEMS && { states, tz: homeZone() }) };
}

/** The name of the file: "time 2026-12-29.csv". */
export const fileName = (log: string, day = today()) => `${log.replace(/[\\/:*?"<>|\s]+/g, " ").trim() || "log"} ${day}.csv`;
