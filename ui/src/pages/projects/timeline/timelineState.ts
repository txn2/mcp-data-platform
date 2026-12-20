import type { TimelineKind, TimelineMark, TimelineQuery } from "@/api/portal/hooks/projectTimeline";

// What a timeline shows, as its address keeps it (#3159), and the drawing's
// arithmetic: ranges, zoom, and which marks stand together.

export type TimelineView = "timeline" | "log";
export type Preset = "week" | "month" | "quarter" | "all";
/** A range of time, in milliseconds. */
export type Range = [from: number, to: number];

export const PRESETS: { key: Preset; label: string; days: number }[] = [
  { key: "week", label: "Week", days: 7 },
  { key: "month", label: "Month", days: 30 },
  { key: "quarter", label: "Quarter", days: 91 },
  { key: "all", label: "All", days: 0 },
];

/** The lanes, in drawing order. */
export const LANES: { kind: TimelineKind; label: string; one: string; color: string }[] = [
  { kind: "project", label: "Project", one: "Project", color: "text-primary" },
  { kind: "site", label: "Sites", one: "Site", color: "text-sky-600 dark:text-sky-400" },
  { kind: "application", label: "Applications", one: "Application", color: "text-green-700 dark:text-green-500" },
  { kind: "automation", label: "Automations", one: "Automation", color: "text-amber-700 dark:text-amber-500" },
  { kind: "asset", label: "Assets", one: "Asset", color: "text-violet-700 dark:text-violet-400" },
  { kind: "knowledge_page", label: "Knowledge", one: "Knowledge", color: "text-teal-700 dark:text-teal-400" },
  { kind: "resource", label: "Resources", one: "Resource", color: "text-slate-600 dark:text-slate-400" },
  { kind: "prompt", label: "Prompts", one: "Prompt", color: "text-rose-700 dark:text-rose-400" },
];

export const lane = (kind: TimelineKind) => LANES.find((l) => l.kind === kind) ?? LANES[0]!;

/** What the address says. A range of its own replaces the preset. */
export interface TimelineState {
  view: TimelineView;
  preset: Preset;
  range?: Range;
  kinds: TimelineKind[];
  actions: string[];
  person: string;
  sub: boolean;
}

const listed = (v: string | null) => (v ? v.split(",").filter(Boolean) : []);

/** readState reads a timeline's address; anything it does not know is as if it were not there. */
export function readState(location: string): TimelineState {
  const q = new URLSearchParams(location.split("?")[1]?.split("#")[0] ?? "");
  const from = Date.parse(q.get("from") ?? "");
  const to = Date.parse(q.get("to") ?? "");
  return {
    view: q.get("view") === "log" ? "log" : "timeline",
    preset: PRESETS.find((p) => p.key === q.get("range"))?.key ?? "all",
    range: from < to ? [from, to] : undefined,
    kinds: LANES.map((l) => l.kind).filter((k) => listed(q.get("kinds")).includes(k)),
    actions: listed(q.get("actions")),
    person: q.get("person") ?? "",
    sub: q.get("sub") === "1",
  };
}

/** stateQuery is the address's query for s, "" for a timeline as it first opens. */
export function stateQuery(s: TimelineState): string {
  const q = new URLSearchParams();
  if (s.view !== "timeline") q.set("view", s.view);
  if (s.range) {
    q.set("from", new Date(s.range[0]).toISOString());
    q.set("to", new Date(s.range[1]).toISOString());
  } else if (s.preset !== "all") q.set("range", s.preset);
  if (s.kinds.length) q.set("kinds", s.kinds.join(","));
  if (s.actions.length) q.set("actions", s.actions.join(","));
  if (s.person) q.set("person", s.person);
  if (s.sub) q.set("sub", "1");
  const out = q.toString();
  return out ? `?${out}` : "";
}

/** filtered reports whether s leaves any entry out. */
export const filtered = (s: TimelineState) => !!s.range || s.preset !== "all" || s.kinds.length > 0 || s.actions.length > 0 || !!s.person;

/** Dropping every filter, keeping the view and the sub-projects. */
export const unfiltered = (s: TimelineState): TimelineState => ({ ...s, preset: "all", range: undefined, kinds: [], actions: [], person: "" });

export const DAY = 24 * 60 * 60 * 1000;

/** tomorrow is the end of today, in the reader's zone. */
export function tomorrow(now: number): number {
  const d = new Date(now);
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1).getTime();
}

/** rangeOf is the range s covers, undefined for the whole of the project. */
export function rangeOf(s: TimelineState, now: number): Range | undefined {
  if (s.range) return s.range;
  const days = PRESETS.find((p) => p.key === s.preset)!.days;
  const to = new Date(tomorrow(now));
  return days ? [new Date(to.getFullYear(), to.getMonth(), to.getDate() - days).getTime(), to.getTime()] : undefined;
}

/** queryOf is what the server is asked for s; the drawing has no action filter. */
export function queryOf(s: TimelineState, now: number): TimelineQuery {
  const range = rangeOf(s, now);
  return {
    ...(range ? { from: new Date(range[0]).toISOString(), to: new Date(range[1]).toISOString() } : {}),
    kinds: s.kinds,
    actions: s.view === "log" ? s.actions : [],
    person: s.person,
    sub: s.sub,
  };
}

const MIN_SPAN = 60 * 60 * 1000;
const MAX_SPAN = 20 * 366 * DAY;

/** zoomed is range scaled by factor about at, between an hour and twenty years. */
export function zoomed([from, to]: Range, factor: number, at = (from + to) / 2): Range {
  const span = Math.min(MAX_SPAN, Math.max(MIN_SPAN, (to - from) * factor));
  const start = at - ((at - from) / (to - from)) * span;
  return [Math.round(start), Math.round(start + span)];
}

/** wholeRange is the project's whole life with room beside it, never less than a week. */
export function wholeRange(first: number, now: number): Range {
  const to = tomorrow(now);
  const from = Math.min(first - (to - first) * 0.03, to - 7 * DAY);
  return [Math.round(from), to];
}

/** Marks that stand together in the drawing. */
export interface Cluster {
  x: number;
  from: string;
  to: string;
  count: number;
  rolledBack: number;
}

/** cluster joins the marks that would overlap, apart being how far two must stand. */
export function cluster(marks: TimelineMark[], x: (at: number) => number, apart: number): Cluster[] {
  const out: Cluster[] = [];
  for (const m of marks) {
    const at = x((Date.parse(m.from) + Date.parse(m.to)) / 2);
    const last = out[out.length - 1];
    if (last && at - last.x < apart) {
      last.x = (last.x * last.count + at * m.count) / (last.count + m.count);
      last.to = m.to;
      last.count += m.count;
      last.rolledBack += m.rolled_back;
    } else out.push({ x: at, from: m.from, to: m.to, count: m.count, rolledBack: m.rolled_back });
  }
  return out;
}

/** after is a moment just past an entry's, so a range that ends there holds it. */
export const after = (iso: string) => new Date(Date.parse(iso) + 1).toISOString();

/** A dashed line across the drawing, at its place, with its word beside it. */
export interface PlacedMoment {
  word: "Created" | "Today";
  at: number;
  /** Where the word begins, or ends when it is left of the line. */
  text: number;
  end: boolean;
}

/** How wide a moment's word is drawn, with the gap to what is beside it. */
const WORD = 48;

/** momentsOf places the project's creation and today, those in the drawing, with words that do not cover each other. */
export function momentsOf(created: number, today: number, [left, right]: Range): PlacedMoment[] {
  const seen = (at: number) => at >= left - 2 && at <= right + 2;
  const middle = (left + right) / 2;
  const near = seen(created) && seen(today) && today - created < 2 * WORD;
  // Two lines close together take their words on one side, one past the other.
  const end = (at: number) => (near ? today : at) > middle;
  const beside = (at: number) => at + (end(at) ? -5 : 5);
  const placed: PlacedMoment[] = [
    { word: "Created", at: created, end: end(created), text: near && end(created) ? Math.min(beside(created), beside(today) - WORD) : beside(created) },
    { word: "Today", at: today, end: end(today), text: near && !end(today) ? Math.max(beside(today), beside(created) + WORD) : beside(today) },
  ];
  return placed.filter((m) => seen(m.at));
}
