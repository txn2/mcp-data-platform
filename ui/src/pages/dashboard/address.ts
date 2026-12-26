import type { RangeKey, TimeRange } from "@/lib/chartTime";
import { homeZone, wallTime } from "@/lib/fieldTime";
import { readDays, writeDays, writeMoments } from "@/lib/list";

// The addresses of the Dashboard: a path for each tab, one time for all of
// them in `at`, and the lists that its numbers lead to.

export type TabId = "mcp" | "api" | "health" | "indexing" | "events" | "delivery";

export interface DashboardTab {
  id: TabId;
  name: string;
  path: string;
  /** What it shows, in one sentence. */
  about: string;
}

export const DASHBOARD_TABS: DashboardTab[] = [
  { id: "mcp", name: "MCP", path: "/admin", about: "What people and assistants asked the platform for, and what failed." },
  { id: "api", name: "API Gateway", path: "/admin/audit/api", about: "Requests to and from connected APIs." },
  { id: "health", name: "Health", path: "/admin/audit/health", about: "Every running copy of the platform, and what it depends on." },
  { id: "indexing", name: "Indexing", path: "/admin/audit/indexing", about: "Whether search covers everything, and what could not be indexed." },
  { id: "events", name: "Events", path: "/admin/audit/events", about: "Every call of a tool and every change that the platform recorded, one by one." },
  { id: "delivery", name: "Delivery history", path: "/admin/audit/delivery", about: "Emails and messages to channels, and whether they were sent." },
];

export interface DashboardPlace {
  tab: DashboardTab;
  /** The address names no tab. */
  lost: boolean;
  /** One connection of the API Gateway tab, and one endpoint of it. */
  connection?: string;
  endpoint?: string;
  range: TimeRange;
  /** The time as the server and the lists take it. */
  at: string;
}

const RANGE_KEYS: RangeKey[] = ["1h", "6h", "24h", "7d", "30d", "90d"];
const USUAL: TimeRange = { key: "7d" };

/** The time an address asks for, or the usual one of the page. */
export function readRange(at: string | null, usual: TimeRange = USUAL): TimeRange {
  const key = RANGE_KEYS.find((k) => k === at);
  if (key) return { key };
  const days = readDays(at ?? undefined);
  return days?.from && days.to ? { key: "own", ...days } : usual;
}

export const writeRange = (range: TimeRange): string => (range.key === "own" ? writeDays(range.from, range.to)[0]! : range.key);

const decoded = (text: string) => {
  try {
    return decodeURIComponent(text);
  } catch {
    return text;
  }
};

const splitPath = (path: string) => {
  const at = path.search(/[?#]/);
  return at < 0 ? { route: path, query: new URLSearchParams() } : { route: path.slice(0, at), query: new URLSearchParams(path.slice(at).replace(/#.*$/, "")) };
};

/** What an address of the Dashboard shows. */
export function readPlace(path: string): DashboardPlace {
  const { route, query } = splitPath(path);
  const [part = "", name] = route.replace(/^\/admin(\/audit)?\/?/, "").split("/");
  const tab = part === "" ? DASHBOARD_TABS[0] : DASHBOARD_TABS.find((t) => t.id === part && t.id !== "mcp");
  const range = readRange(query.get("at"));
  const connection = tab?.id === "api" && name ? decoded(name) : undefined;
  return { tab: tab ?? DASHBOARD_TABS[0]!, lost: !tab, connection, endpoint: connection && (query.get("endpoint") ?? undefined), range, at: writeRange(range) };
}

/** The same address with another time. */
export function withRange(path: string, range: TimeRange): string {
  const [, route = "", search = ""] = /^([^?#]*)(\?[^#]*)?/.exec(path) ?? [];
  const q = new URLSearchParams(search);
  q.set("at", writeRange(range));
  return `${route}?${q}`;
}

/** An address with a time, which the usual one leaves out. */
function withTime(path: string, at: string, more: Record<string, string> = {}): string {
  const q = new URLSearchParams(more);
  if (at !== USUAL.key) q.set("at", at);
  const text = q.toString();
  return text ? `${path}?${text}` : path;
}

/** The lists of the last two tabs have a time of their own among their filters. */
export const tabPath = (tab: DashboardTab, at: string) => (tab.id === "events" || tab.id === "delivery" ? tab.path : withTime(tab.path, at));

export const apiPath = (at: string, connection?: string, endpoint?: string) =>
  withTime(connection ? `/admin/audit/api/${encodeURIComponent(connection)}` : "/admin/audit/api", at, endpoint ? { endpoint } : {});

/** What each filter is set to, and `sort` for another order. */
export type Filters = Record<string, string | string[] | undefined>;

export function listPath(path: string, at: string | undefined, { sort, ...filters }: Filters): string {
  const q = new URLSearchParams();
  if (typeof sort === "string") q.set("sort", sort);
  if (at) q.set("f.at", at);
  for (const [k, v] of Object.entries(filters)) for (const one of [v ?? []].flat()) q.append(`f.${k}`, one);
  return `${path}?${q}`;
}

/** The runs of the Indexing tab, with the time of its charts left as it is. */
export function runsPath(path: string, filters: Filters): string {
  const at = splitPath(path).query.get("at");
  const to = listPath("/admin/audit/indexing", undefined, filters);
  return at ? `${to}&${new URLSearchParams({ at })}` : to;
}

/** The kinds of event that are a call of a tool, which the numbers of the MCP tab count. */
export const CALLS = ["mcp_tool_call", "apigateway_invoke"];

/** The recorded calls behind a number. */
export const callsPath = (at: string, filters: Filters = {}) => listPath("/admin/audit/events", at, { event: CALLS, ...filters });
export const eventsPath = (at: string, filters: Filters) => listPath("/admin/audit/events", at, filters);
export const deliveryPath = (at: string | undefined, filters: Filters) => listPath("/admin/audit/delivery", at, filters);

/** Today, where the reader is. */
export const today = () => dayIn(new Date());
const dayIn = (at: Date) => wallTime(at, homeZone()).slice(0, 10);

/** The day a moment is in for the reader, as a filter by time takes it. */
export function dayOf(moment: string): string {
  const day = dayIn(new Date(moment));
  return writeDays(day, day)[0]!;
}

/** The time that one bar of a chart stands for, as a filter by time takes it. */
export function stepOf(steps: { at: string }[], i: number, step: string): string {
  const at = steps[i]!.at;
  if (step === "day") return dayOf(at);
  const from = Date.parse(at);
  // The steps are all as long as the first one.
  const long = Date.parse(steps[1]?.at ?? at) - Date.parse(steps[0]!.at);
  return writeMoments(new Date(from), new Date(from + long));
}

/**
 * The time that the numbers of an answer count, as a filter by time takes it:
 * their list then holds the same rows. Hours are given as two moments, because
 * a chart begins at a full step and "24h" of a list goes back from now. Days
 * are the same for both.
 */
export const countedIn = (at: string, { from, to }: { from: string; to: string }): string => (at.endsWith("h") ? writeMoments(new Date(from), new Date(to)) : at);

/** A time in the middle of a sentence: "last 7 days". The name of a month keeps its capital. */
export const mid = (period: string) => period.replace(/^(Last|Today|Yesterday)\b/, (word) => word.toLowerCase());
