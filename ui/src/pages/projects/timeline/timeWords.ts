import { AtSign, BadgeCheck, Bell, BookOpen, Box, CircleUser, FileText, Folder, FolderKanban, Gauge, Globe, Hash, MessageSquare, MessagesSquare, Plug, Share2, ShieldCheck, SquareCheck, TriangleAlert, UserCheck, Workflow, Zap, type LucideIcon } from "lucide-react";

import { MINE, type TimelineAsked, type TimelineSum } from "@/api/portal/hooks/projectTimeline";
import { splitBody } from "@/lib/mentions";
import { NOTIFICATION_CATEGORIES } from "@/lib/notificationCategories";
import { plural, sayCount, sayHour, sayShortDate } from "@/lib/values";

// What a timeline shows, as its address keeps it, and its times in words.

export const KINDS: { id: string; label: string; short?: string; icon: LucideIcon }[] = [
  { id: "project", label: "Project", icon: FolderKanban },
  { id: "work", label: "Work", icon: SquareCheck },
  { id: "site", label: "Sites", icon: Globe },
  { id: "application", label: "Applications", short: "Apps", icon: Box },
  { id: "automation", label: "Automations", short: "Runs", icon: Workflow },
  { id: "asset", label: "Assets", icon: FileText },
  { id: "knowledge_page", label: "Knowledge", short: "Pages", icon: BookOpen },
  { id: "resource", label: "Resources", short: "Files", icon: Folder },
  { id: "prompt", label: "Prompts", icon: MessageSquare },
];
/** What a person is told of, for their own timeline (#3598). */
const TOLD_ICONS: Record<string, LucideIcon> = {
  share: Share2, comment: MessageSquare, mention: AtSign, chat: MessagesSquare, assigned: UserCheck, approval: BadgeCheck, alert: TriangleAlert, script_run: Zap, budget: Gauge, connection_auth: Plug,
  review_queue: BookOpen, verification: ShieldCheck, channel: Hash, message: FileText, account: CircleUser,
};
export const TOLD = NOTIFICATION_CATEGORIES.map(({ value, label }) => ({ id: value, label, short: label.split(" ")[0]!, icon: TOLD_ICONS[value] ?? Bell }));
export const kindsOf = (id: string) => (id === MINE ? TOLD : KINDS);
export const kindOf = (id: string) => [...KINDS, ...TOLD].find((k) => k.id === id) ?? { id, label: "Other", icon: FileText };

export type RangeKey = "7" | "30" | "90" | "all" | "own";
export const RANGES: { value: RangeKey; label: string; short: string }[] = [
  { value: "7", label: "7 days", short: "7 d" },
  { value: "30", label: "30 days", short: "30 d" },
  { value: "90", label: "90 days", short: "90 d" },
  { value: "all", label: "All time", short: "All" },
  { value: "own", label: "Custom range", short: "Custom" },
];
/** What the ranges were called in addresses written before. */
const FORMER: Record<string, RangeKey> = { week: "7", month: "30", quarter: "90" };

/** One kind in one piece of time, chosen in the drawing. */
export interface ChosenCell {
  kind: string;
  from: string;
  to: string;
}

export interface TimeLook extends Omit<TimelineAsked, "from" | "to"> {
  view: "time" | "log" | "";
  range: RangeKey;
  /** Days, or moments, of one's own. */
  from: string;
  to: string;
  /** Runs without a problem are listed too. */
  runs: boolean;
  cell: ChosenCell | null;
}

const listed = (v: string | null) => (v ?? "").split(",").filter(Boolean);
const isTime = (v: string | null): v is string => v !== null && !Number.isNaN(Date.parse(v));

function readCell(v: string | null): ChosenCell | null {
  const [kind = "", from = "", to = ""] = (v ?? "").split(",");
  return kind && isTime(from) && isTime(to) ? { kind, from, to } : null;
}

function readRange(q: URLSearchParams): RangeKey {
  if (isTime(q.get("from")) && isTime(q.get("to"))) return "own";
  const said = q.get("range") ?? "";
  return FORMER[said] ?? RANGES.find((r) => r.value === said && said !== "own")?.value ?? "30";
}

/** Reads a timeline's address. What it does not know is as if it were not there. */
export function readLook(location: string): TimeLook {
  const q = new URLSearchParams(location.split("#")[0]!.split("?")[1] ?? "");
  const view = q.get("view");
  return {
    view: view === "log" || view === "time" ? view : "",
    range: readRange(q),
    from: q.get("from") ?? "",
    to: q.get("to") ?? "",
    kinds: listed(q.get("kinds")),
    what: listed(q.get("what")),
    who: listed(q.get("who") ?? q.get("person")),
    wrong: q.get("wrong") === "1",
    // On unless it was turned off, so that the work of a sub-project is never left out unsaid (#3735).
    sub: q.get("sub") !== "0",
    q: q.get("q") ?? "",
    runs: q.get("runs") === "1",
    cell: readCell(q.get("cell")),
  };
}

/** The address of a timeline that looks so. */
const rangeWords = (look: TimeLook): [string, string][] => (look.range === "own" ? [["from", look.from], ["to", look.to]] : [["range", look.range === "30" ? "" : look.range]]);

export function writeLook(path: string, look: TimeLook): string {
  const { cell } = look;
  const q = new URLSearchParams();
  const said: [string, string | false][] = [
    ["view", look.view],
    ...rangeWords(look),
    ["kinds", look.kinds.join(",")],
    ["what", look.what.join(",")],
    ["who", look.who.join(",")],
    ["wrong", look.wrong && "1"],
    ["sub", !look.sub && "0"],
    ["q", look.q],
    ["runs", look.runs && "1"],
    ["cell", cell !== null && [cell.kind, cell.from, cell.to].join(",")],
  ];
  for (const [key, value] of said) if (value) q.set(key, value);
  const text = q.toString();
  return text ? `${path}?${text}` : path;
}

export const NO_FILTERS: Pick<TimeLook, "kinds" | "what" | "who" | "wrong" | "q"> = { kinds: [], what: [], who: [], wrong: false, q: "" };
export const isNarrowed = (l: TimeLook) => Boolean(l.kinds.length || l.what.length || l.who.length || l.wrong || l.q.trim());

const HOUR = 3_600_000;
export const DAY = 24 * HOUR;

/** Midnight so many days from today, where the reader is. */
export function dayStart(days = 0, from = new Date()): Date {
  return new Date(from.getFullYear(), from.getMonth(), from.getDate() + days);
}
export const dayOf = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
const DAY_ONLY = /^\d{4}-\d{2}-\d{2}$/;

/** Where a day or a moment starts, and where it ends when it is the last one. */
const startOf = (v: string) => (DAY_ONLY.test(v) ? new Date(`${v}T00:00:00`) : new Date(v));
const endOf = (v: string) => (DAY_ONLY.test(v) ? dayStart(1, new Date(`${v}T00:00:00`)) : new Date(v));

/** The time that is shown. Without a start it is since the first change. */
export interface Span {
  from?: Date;
  to: Date;
}

/** Where the timeline ends: today, or the last day that something is planned for (#3594). */
export const lastOf = (planned?: string): Date => (planned && endOf(planned) > dayStart(1) ? endOf(planned) : dayStart(1));

/** So many days back, and as many ahead while something is planned there. */
export function spanOf(look: Pick<TimeLook, "range" | "from" | "to">, planned?: string): Span {
  if (look.range === "own") return { from: startOf(look.from), to: endOf(look.to) };
  const last = lastOf(planned);
  if (look.range === "all") return { to: last };
  const [n, ahead] = [Number(look.range), dayStart(Number(look.range))];
  return { from: dayStart(1 - n), to: last < ahead ? last : ahead };
}

const isMidnight = (d: Date) => d.getTime() === dayStart(0, d).getTime();

/** A time as the address and the server read it: whole days as days. */
export function spanWords({ from, to }: { from: Date; to: Date }): { from: string; to: string } {
  if (isMidnight(from) && isMidnight(to)) return { from: dayOf(from), to: dayOf(dayStart(-1, to)) };
  return { from: from.toISOString(), to: to.toISOString() };
}

/** What the server is asked for. */
export function askedOf(look: TimeLook, planned?: string): TimelineAsked {
  const { kinds, what, who, wrong, q, sub } = look;
  const { from, to } = spanOf(look, planned);
  return { ...(from && spanWords({ from, to })), kinds, what, who, wrong, q: q.trim(), sub };
}

export const sayDay = (d: Date) => sayShortDate(d);

/** "Nov 23 to Dec 22", "Dec 18, 9:00 AM to 10:00 AM" */
export function saySpan(from: Date, to: Date): string {
  if (to.getTime() - from.getTime() < 23 * HOUR) return `${sayDay(from)}, ${sayHour(from)} to ${sayHour(to)}`;
  const [a, b] = [sayDay(from), sayDay(new Date(to.getTime() - 1))];
  return a === b ? a : `${a} to ${b}`;
}

/** The same length of time, earlier or later. It never goes past the end. */
export function shifted(from: Date, to: Date, way: -1 | 1, end = dayStart(1)): { from: Date; to: Date } {
  const days = Math.round((to.getTime() - from.getTime()) / DAY);
  const move = (d: Date) => (days < 1 ? new Date(d.getTime() + way * (to.getTime() - from.getTime())) : new Date(d.getFullYear(), d.getMonth(), d.getDate() + way * days, d.getHours()));
  const next = { from: move(from), to: move(to) };
  if (next.to <= end) return next;
  return { from: new Date(next.from.getTime() - (next.to.getTime() - end.getTime())), to: end };
}

/** "23 changes, 311 runs" and how many of them failed. */
export function saySum({ changes, runs, failed }: TimelineSum, one = "change"): { text: string; failed: string } {
  const text = [changes > 0 && plural(changes, one), runs > 0 && plural(runs, "run")].filter(Boolean).join(", ");
  return { text: text || (failed ? "" : "Nothing"), failed: failed > 0 ? `${sayCount(failed)} failed` : "" };
}
export const plainSum = (s: TimelineSum, one?: string) => { const { text, failed } = saySum(s, one); return [text, failed].filter(Boolean).join(", "); };

/** The people named in a text, and the text with their names in place of their addresses. */
export const peopleIn = (text: string) => splitBody(text).flatMap((s) => (s.kind === "mention" ? [s.email] : []));
export const withNames = (text: string, names: Record<string, string>) => splitBody(text).map((s) => (s.kind === "mention" ? `@${names[s.email.toLowerCase()] ?? s.email}` : s.text)).join("");
