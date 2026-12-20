import type { TimelineEntry } from "@/api/portal/hooks/projectTimeline";
import { formatUser } from "@/lib/formatUser";
import { DAY, lane } from "./timelineState";

// The words and dates a timeline is written in (#3159).

const ACTIONS: Record<string, string> = {
  attribute_group_added: "Attribute group added",
  attribute_group_removed: "Attribute group removed",
  attribute_changed: "Attribute changed",
  described: "Description changed",
  environment_changed: "Environment changed",
  marked: "Status changed",
  member_added: "Added to the team",
  member_removed: "Removed from the team",
  moved: "Moved",
  ran: "Runs",
  related: "Related",
  role_changed: "Role changed",
  rolled_back: "Rolled back",
  unrelated: "No longer related",
};

/** actionLabel is an action as the Action filter lists it. */
export const actionLabel = (a: string) => ACTIONS[a] ?? a.charAt(0).toUpperCase() + a.slice(1).replace(/_/g, " ");

const day = (d: Date, now: Date) => d.toLocaleDateString(undefined, { month: "short", day: "numeric", ...(d.getFullYear() === now.getFullYear() ? {} : { year: "numeric" }) });

/** dayLabel is a day's heading: "Today, Dec 19", "Dec 18", with the year where it is not this one. */
export function dayLabel(iso: string, now = new Date()): string {
  const d = new Date(iso);
  return d.toDateString() === now.toDateString() ? `Today, ${day(d, now)}` : day(d, now);
}

export const timeLabel = (iso: string) => new Date(iso).toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" });

/** spanLabel is one day, or the first and the last of several. */
export function spanLabel(from: string, to: string, now = new Date()): string {
  const [a, b] = [new Date(from), new Date(to)];
  return a.toDateString() === b.toDateString() ? day(a, now) : `${day(a, now)} to ${day(b, now)}`;
}

/** whoLabel is who an entry names: a person, "agent for" one, or what started a day's runs. */
export function whoLabel(e: Pick<TimelineEntry, "actor" | "agent" | "who">): string {
  if (!e.actor) return e.who ?? "";
  const name = formatUser(e.actor, e.actor.includes(":") ? undefined : e.actor);
  return e.agent ? `agent for ${name}` : name;
}

/** createdLine says when a project with nothing else yet was made. */
export function createdLine(at: string, by: string | undefined, now = new Date()): string {
  const today = new Date(at).toDateString() === now.toDateString();
  return `Created ${today ? "today" : day(new Date(at), now)}${by ? ` by ${formatUser(by, by)}` : ""}. Changes to the project and its work show here as they happen.`;
}

/** byDay groups entries, newest first, under the day each is of. A run row's is the day it counts. */
export function byDay(entries: TimelineEntry[]): { key: string; at: string; entries: TimelineEntry[] }[] {
  const out: { key: string; at: string; entries: TimelineEntry[] }[] = [];
  for (const e of entries) {
    const at = e.runs?.from ?? e.at;
    const key = new Date(at).toDateString();
    if (out[out.length - 1]?.key !== key) out.push({ key, at, entries: [] });
    out[out.length - 1]!.entries.push(e);
  }
  return out;
}

/** A character Markdown reads as markup, written so that it is read as itself. */
const plain = (s: string) => s.replace(/[\\`*_[\]<>#|~]/g, "\\$&").replace(/\s+/g, " ");

/** markdownOf is entries as a list under each day, for an update to someone. */
export function markdownOf(entries: TimelineEntry[], origin: string): string {
  return byDay(entries)
    .map(({ at, entries: rows }) => {
      const lines = rows.map((e) => {
        const what = e.path ? `[${plain(e.summary)}](${origin}${e.path.replace(/\)/g, "%29")})` : plain(e.summary);
        const who = whoLabel(e);
        const facts = [lane(e.kind).one, e.runs ? "all day" : timeLabel(e.at), ...(who ? [plain(who)] : [])].join(", ");
        return `- ${what} (${facts})${e.note ? `: ${plain(e.note)}` : ""}`;
      });
      return `## ${new Date(at).toLocaleDateString(undefined, { month: "long", day: "numeric", year: "numeric" })}\n\n${lines.join("\n")}`;
    })
    .join("\n\n");
}

/** ticksOf are the moments an axis names over a range, each with its words. */
export function ticksOf([from, to]: [number, number], ticks: Date[]): { at: number; text: string }[] {
  const span = to - from;
  const opts: Intl.DateTimeFormatOptions =
    span <= 2 * DAY ? { hour: "numeric", minute: "2-digit" } : span <= 10 * DAY ? { weekday: "short", day: "numeric" } : span <= 400 * DAY ? { month: "short", day: "numeric" } : { month: "short", year: "numeric" };
  return ticks.map((t) => ({ at: t.getTime(), text: span <= 2 * DAY ? t.toLocaleTimeString(undefined, opts) : t.toLocaleDateString(undefined, opts) }));
}
