import type { ReportAsked } from "@/api/portal/hooks/logReport";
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

export interface ReportLook {
  /** What is left out is the first choice there is. */
  log?: string;
  show?: string;
  rows?: string;
  columns?: string;
  dates: Dates;
  project?: string;
  currency?: string;
}

const KEYS = ["log", "show", "rows", "columns", "project", "currency"] as const;

/** The parts of an address: "/work", its search and "#reports". */
function split(location: string): [route: string, query: URLSearchParams, hash: string] {
  const { pathname, search, hash } = new URL(location, "http://portal");
  return [pathname, new URLSearchParams(search), hash];
}

export function readReport(location: string): ReportLook {
  const [, q] = split(location);
  const set = KEYS.flatMap((k) => (q.get(k) ? [[k, q.get(k)]] : []));
  return { ...Object.fromEntries(set), dates: DATES.find((d) => d.value === q.get("dates"))?.value ?? AT_FIRST };
}

export function writeReport(location: string, look: ReportLook): string {
  const [route, , hash] = split(location);
  const q = new URLSearchParams();
  for (const key of KEYS) if (look[key]) q.set(key, look[key]);
  if (look.dates !== AT_FIRST) q.set("dates", look.dates);
  return `${route}${q.size > 0 ? `?${q}` : ""}${hash}`;
}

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
export function askedOf({ dates, ...look }: ReportLook, log: string, project?: string): ReportAsked {
  return { ...look, log, project: project ?? look.project, ...spanOf(dates) };
}

/** The name of the file: "time 2026-12-29.csv". */
export const fileName = (log: string, day = today()) => `${log.replace(/[\\/:*?"<>|\s]+/g, " ").trim() || "log"} ${day}.csv`;
