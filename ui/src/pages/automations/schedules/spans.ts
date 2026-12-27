import type { Mark, MarkKind, Span, TimelineMore, TimelineRow } from "@/api/automations/schedules";
import { DAY, dayNumber, startOfDay } from "@/lib/scheduleCron";
import { placeIn, type TimelineSpan } from "@/lib/scheduleTimeline";
import { capital, dayText, listed, nearDay, timeOf, type Here } from "@/lib/scheduleWords";
import { compareNames } from "@/lib/sortByName";
import type { Tone } from "@/lib/status";
import { plural, sayCount } from "@/lib/values";
import { saySchedule, titleOf } from "../words";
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

/** How often it runs, and that it does not run now: "Every 10 minutes, 144 a day". */
export function sayRhythm({ schedule: s }: TimelineRow): string {
  const often = s.runs_per_day ? `${sayCount(s.runs_per_day)} a day` : "";
  const stands = { paused: "paused", off: "automation turned off", ended: "ended" }[s.state as string];
  return [saySchedule(s), often, stands].filter(Boolean).join(", ");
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

export const hasRuns = (row: TimelineRow) => row.marks.length > 0 || Object.keys(row.lines ?? {}).length > 0 || (row.bars ?? []).length > 0;

/** The parts of the timeline, by how often a schedule runs (#3646). */
export const PARTS = { set: "At set times", hours: "Every few hours", minutes: "Every few minutes" };
export type PartId = keyof typeof PARTS;
export const partOf = ({ schedule: { how_often: often } }: TimelineRow): PartId => (often === "hours" || often === "minutes" ? often : "set");

export interface Run {
  at: number;
  what: MarkKind;
}
export interface Stretch {
  what: MarkKind;
  from: number;
  to: number;
}
/** A row with every run that was sent, in their order. */
export interface Drawn {
  row: TimelineRow;
  runs: Run[];
  /** In place of the runs, where there are too many: the ones that failed stay among `runs`. */
  bars: Stretch[];
  first: number;
}

const MINUTE = 60_000;

function drawnOf(row: TimelineRow, from: number): Drawn {
  const lines = Object.entries(row.lines ?? {}) as [MarkKind, number[]][];
  const runs = [...row.marks.map((m) => ({ at: at(m), what: m.what })), ...lines.flatMap(([what, minutes]) => minutes.map((m) => ({ at: from + m * MINUTE, what })))].sort((a, b) => a.at - b.at);
  const bars = (row.bars ?? []).map((b) => ({ what: b.what, from: new Date(b.from).getTime(), to: new Date(b.to).getTime() }));
  return { row, runs, bars, first: Math.min(...bars.map((b) => b.from), runs[0]?.at ?? Infinity) };
}

const nameOf = ({ row }: Drawn) => titleOf(row.schedule.automation);
const perDay = ({ row }: Drawn) => row.schedule.runs_per_day ?? 0;
const byFirst = (a: Drawn, b: Drawn) => a.first - b.first || compareNames(nameOf(a), nameOf(b));
const byOften = (a: Drawn, b: Drawn) => perDay(b) - perDay(a) || compareNames(nameOf(a), nameOf(b));

export interface Part {
  id: PartId;
  rows: Drawn[];
  /** How many of them had a run that failed. */
  failed: number;
}

/** The rows with a run, by part: at set times in the order of their first run, the others from the most frequent on. */
export function partsOf(rows: TimelineRow[], from: number): Part[] {
  const all = rows.filter(hasRuns).map((r) => drawnOf(r, from));
  return (Object.keys(PARTS) as PartId[])
    .map((id) => ({ id, rows: all.filter((d) => partOf(d.row) === id).sort(id === "set" ? byFirst : byOften) }))
    .filter((p) => p.rows.length > 0)
    .map((p) => ({ ...p, failed: p.rows.filter((d) => d.row.counts.failed).length }));
}

const FEW = 48;
const APART = 5;
const COMING: MarkKind[] = ["planned", "paused"];
const ODD: MarkKind[] = ["failed", "skipped"];

export interface Drawing {
  /** Marks for few runs, lines for many, bars where lines would be closer than 5 px. */
  as: "marks" | "lines" | "bars";
  runs: Run[];
  bars: Stretch[];
}

/** How a row is drawn on `width` pixels that stand for `time` milliseconds. */
export function drawingOf({ runs, bars }: Drawn, width: number, time: number): Drawing {
  if (bars.length > 0) return { as: "bars", runs, bars };
  if (runs.length <= FEW) return { as: "marks", runs, bars };
  const gaps = runs.slice(1).map((r, i) => r.at - runs[i]!.at).sort((a, b) => a - b);
  if ((gaps[Math.floor(gaps.length / 2)]! / time) * width >= APART) return { as: "lines", runs, bars };
  const stretch = (what: MarkKind, own: Run[]): Stretch[] => (own.length ? [{ what, from: own[0]!.at, to: own[own.length - 1]!.at }] : []);
  return {
    as: "bars",
    runs: runs.filter((r) => ODD.includes(r.what)),
    bars: [...stretch("done", runs.filter((r) => !COMING.includes(r.what))), ...COMING.flatMap((what) => stretch(what, runs.filter((r) => r.what === what)))],
  };
}

/** How many of some runs start in each part of the drawing, as the server counts those of all. */
export function startsOf(rows: Drawn[], span: TimelineSpan, by: Span): number[] {
  const { bar } = SPANS[by];
  const out = Array.from({ length: Math.max(1, (span.days * 24) / bar) }, () => 0);
  for (const { at: when, what } of rows.flatMap((r) => r.runs)) if (what !== "paused") out[barAt(when, span, by)]! += 1;
  return out;
}

/** Which bar over the drawing a time is in. */
export const barAt = (when: number, span: TimelineSpan, by: Span) => Math.min((span.days * 24) / SPANS[by].bar - 1, Math.max(0, Math.floor((when - span.from) / (SPANS[by].bar * 60 * MINUTE))));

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

/** The span of an answer. While another is read, the old rows stay where they were. */
export function spanOf({ from, to }: Pick<TimelineMore, "from" | "to">, zone: string): { by: Span; span: TimelineSpan } {
  const [start, end] = [new Date(from).getTime(), new Date(to).getTime()];
  const days = Math.round((end - start) / DAY);
  const by = (Object.keys(SPANS) as Span[]).find((s) => SPANS[s].days === days) ?? "day";
  return { by, span: { first: dayNumber(start, zone), days, from: start, to: end } };
}

/** The day one press away, as long as it lies in the years that can be shown. */
export function moved(by: Span, day: number, dir: 1 | -1): string | null {
  const id = dayId(day + dir * SPANS[by].step);
  return id < FIRST_DAY || id > LAST_DAY ? null : id;
}
