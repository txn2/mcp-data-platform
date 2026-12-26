import type { Mark, MarkKind, Span, TimelineRow } from "@/api/automations/schedules";
import { DAY, dayNumber, startOfDay } from "@/lib/scheduleCron";
import { placeIn, type TimelineSpan } from "@/lib/scheduleTimeline";
import { capital, dayText, listed, nearDay, timeOf, type Here } from "@/lib/scheduleWords";
import { compareNames } from "@/lib/sortByName";
import type { Tone } from "@/lib/status";
import { plural, sayCount } from "@/lib/values";
import { dayId } from "./scheduleText";

// The stretch of time that the timeline shows, and what it says about it.

interface Shape {
  label: string;
  days: number;
  /** How far one press goes. */
  step: number;
  /** The hours that one bar stands for. */
  bar: number;
  each: string;
  within: string;
  back: string;
  on: string;
}

export const SPANS: Record<Span, Shape> = {
  day: { label: "Day", days: 1, step: 1, bar: 1, each: "hour", within: "on this day", back: "The day before", on: "The next day" },
  week: { label: "Week", days: 7, step: 7, bar: 6, each: "period of 6 hours", within: "in this week", back: "The week before", on: "The next week" },
  quarter: { label: "3 months", days: 91, step: 28, bar: 168, each: "week", within: "in these 3 months", back: "Four weeks earlier", on: "Four weeks later" },
};

export const FIRST_DAY = "2026-01-01";
export const LAST_DAY = "2031-12-31";

/** The days on screen: the chosen one, or the weeks from its Monday. */
export function spanAt(by: Span, day: number, zone: string): TimelineSpan {
  const { days } = SPANS[by];
  const first = days === 1 ? day : day - ((new Date(day * DAY).getUTCDay() + 6) % 7);
  return { first, days, from: startOfDay(first, zone), to: startOfDay(first + days, zone) };
}

/** "Dec 22", with the year where it is not this one. */
const shortDay = (day: number, here: Here) => dayText(day, here).replace(/^\w+, /, "");
const weekday = (day: number, here: Here) => dayText(day, here).slice(0, 3);

/** "Today, Tuesday, Dec 22", "Dec 21 to Dec 27". */
export function captionOf(span: TimelineSpan, here: Here): string {
  const last = span.first + span.days - 1;
  if (span.days > 1) return `${shortDay(span.first, here)} to ${shortDay(last, here)}`;
  const near = nearDay(span.from, here.zone, here);
  return `${near ? `${capital(near)}, ` : ""}${dayText(span.first, here)}`;
}

const at = (m: Mark) => new Date(m.at).getTime();
export const placeOf = (span: TimelineSpan, zone: string) => {
  const place = placeIn(span, zone);
  return (when: string | number) => `${(place(typeof when === "number" ? when : new Date(when).getTime()) * 100).toFixed(2)}%`;
};

export const MARK: Record<MarkKind, { word: string; counted: string; tone: Tone }> = {
  done: { word: "Done", counted: "done", tone: "ok" },
  failed: { word: "Failed", counted: "failed", tone: "bad" },
  skipped: { word: "Did not run", counted: "did not run", tone: "warn" },
  other: { word: "Stopped early", counted: "stopped early", tone: "off" },
  running: { word: "Running", counted: "running", tone: "go" },
  planned: { word: "Planned", counted: "planned", tone: "wait" },
  paused: { word: "Paused or turned off", counted: "do not run", tone: "off" },
};
export const KINDS = Object.keys(MARK) as MarkKind[];

/** "2 done, 1 failed and 3 planned". */
export const sayCounts = (counts: TimelineRow["counts"]): string => listed(KINDS.filter((k) => counts[k]).map((k) => `${sayCount(counts[k]!)} ${MARK[k].counted}`));

/** When a run was, as shortly as the span allows. */
export function whenIn(span: TimelineSpan, when: number, here: Here): string {
  const time = timeOf(when, here.zone);
  if (span.days === 1) return time;
  const day = dayNumber(when, here.zone);
  return span.days > 7 ? `${shortDay(day, here)}, ${time}` : `${weekday(day, here)} ${time}`;
}

const NAMED = 5;

/** The runs that failed or did not start, of a schedule with too many runs to list. */
export function sayOdd({ marks }: TimelineRow, span: TimelineSpan, here: Here): string {
  return (["failed", "skipped"] as const)
    .map((kind) => ({ kind, own: marks.filter((m) => m.what === kind) }))
    .filter(({ own }) => own.length > 0)
    .map(({ kind, own }) => {
      const more = own.length - NAMED;
      return `${MARK[kind].word}: ${listed([...own.slice(0, NAMED).map((m) => whenIn(span, at(m), here)), ...(more > 0 ? [plural(more, "more time")] : [])])}.`;
    })
    .join(" ");
}

export const hasRuns = (row: TimelineRow) => row.band || row.marks.length > 0;
const firstOf = (row: TimelineRow) => (row.band ? 0 : at(row.marks[0]!));

/** The rows with a run in the span, by their first one. */
export const inOrder = (rows: TimelineRow[]) => rows.filter(hasRuns).sort((a, b) => firstOf(a) - firstOf(b) || compareNames(a.schedule.automation.display_name, b.schedule.automation.display_name));

export interface Tick {
  at: string;
  text: string;
  /** A phone has no room for all of them. */
  phone?: boolean;
}

export function ticksOf(by: Span, span: TimelineSpan, here: Here): Tick[] {
  if (by === "day") return [0, 3, 6, 9, 12, 15, 18, 21].map((h) => ({ at: `${(h / 24) * 100}%`, text: `${h % 12 || 12} ${h < 12 ? "AM" : "PM"}` }));
  const step = by === "week" ? 1 : 14;
  return Array.from({ length: 7 }, (_, i) => {
    const day = span.first + i * step;
    const text = by === "week" ? `${weekday(day, here)} ${new Date(day * DAY).getUTCDate()}` : shortDay(day, here);
    return { at: `${((i * step) / span.days) * 100}%`, text };
  });
}

/** The day one press away, as long as it lies in the years that can be shown. */
export function moved(by: Span, day: number, dir: 1 | -1): string | null {
  const id = dayId(day + dir * SPANS[by].step);
  return id < FIRST_DAY || id > LAST_DAY ? null : id;
}
