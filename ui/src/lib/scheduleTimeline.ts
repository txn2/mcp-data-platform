// Where the runs of many schedules stand on one day or one week (#3288). The
// page brings the runs; this lays them out and says what stands out.
import { DAY, dayNumber, startOfDay, wallAt } from "./scheduleCron";
import { capital, dayText, listed, nearDay, timeOf, type Here } from "./scheduleWords";
import type { Tone } from "./status";

export type RunState = "done" | "failed" | "missed" | "running" | "late" | "planned" | "off";

export interface TimelineRun {
  at: number;
  state: RunState;
}

/** The day or the week a day lies in. */
export interface TimelineRange {
  by: "day" | "week";
  /** Counted from 1970, on the reader's own clock. */
  day: number;
}

export interface TimelineSpan {
  first: number;
  days: number;
  from: number;
  to: number;
}

/** How a run went or will go, in the words of a list, and in a count. */
export const RUN_WORDS: Record<RunState, { word: string; counted: string; tone: Tone }> = {
  done: { word: "Done", counted: "done", tone: "ok" },
  failed: { word: "Failed", counted: "failed", tone: "bad" },
  missed: { word: "Did not run", counted: "did not run", tone: "warn" },
  running: { word: "Running", counted: "running", tone: "go" },
  late: { word: "Has not started yet", counted: "overdue", tone: "warn" },
  planned: { word: "Planned", counted: "planned", tone: "wait" },
  off: { word: "Paused, does not run", counted: "paused", tone: "off" },
};
const ORDER: RunState[] = ["done", "failed", "missed", "running", "late", "planned", "off"];

export const today = (here: Here): number => dayNumber(here.now, here.zone);

/** The stretch a range covers, for the page to ask for its runs. */
export function spanOf(range: TimelineRange, zone: string): TimelineSpan {
  const days = range.by === "week" ? 7 : 1;
  // A week starts on Monday.
  const first = days === 7 ? range.day - ((new Date(range.day * DAY).getUTCDay() + 6) % 7) : range.day;
  return { first, days, from: startOfDay(first, zone), to: startOfDay(first + days, zone) };
}

export function spanText(span: TimelineSpan, here: Here): string {
  if (span.days > 1) return `${dayText(span.first, here)} to ${dayText(span.first + span.days - 1, here)}`;
  const near = nearDay(span.from, here.zone, here);
  return `${near ? `${capital(near)}, ` : ""}${dayText(span.first, here)}`;
}

/** How far into the span a moment is, from 0 to 1, on the reader's clock. */
export function placeIn(span: TimelineSpan, zone: string): (at: number) => number {
  const width = span.days * DAY;
  const start = wallAt(span.from, zone);
  // Reading the clock for each of thousands of runs is slow, and needed only
  // when it changes within the span.
  const steady = wallAt(span.to, zone) - start === span.to - span.from;
  return (at) => ((steady ? start + (at - span.from) : wallAt(at, zone)) - span.first * DAY) / width;
}

export interface Lane<S> {
  schedule: S;
  runs: TimelineRun[];
  /** It runs so often that single marks would cover each other. */
  allDay: boolean;
}

export const lanesOf = <S extends { runs: TimelineRun[] }>(schedules: S[], span: TimelineSpan): Lane<S>[] =>
  schedules.map((schedule) => {
    const runs = schedule.runs.filter((r) => r.at >= span.from && r.at < span.to).sort((a, b) => a.at - b.at);
    return { schedule, runs, allDay: runs.length > 24 * span.days };
  });

/** "146 done, 6 failed and 511 planned" */
export function countText(runs: TimelineRun[]): string {
  const counts = ORDER.map((state) => ({ state, n: runs.filter((r) => r.state === state).length }));
  return listed(counts.filter((c) => c.n > 0).map((c) => `${c.n.toLocaleString("en-US")} ${RUN_WORDS[c.state].counted}`));
}

/** "Failed at Mon 1:45 AM and Tue 3:45 AM." for a lane drawn without its marks. */
export function troubleText(runs: TimelineRun[], span: TimelineSpan, here: Here): string {
  const at = (r: TimelineRun) => `${span.days > 1 ? `${dayText(dayNumber(r.at, here.zone), here).slice(0, 3)} ` : ""}${timeOf(r.at, here.zone)}`;
  return (["failed", "missed"] as const)
    .map((state) => ({ state, found: runs.filter((r) => r.state === state) }))
    .filter(({ found }) => found.length > 0)
    .map(({ state, found }) => {
      const more = found.length - 5;
      return `${RUN_WORDS[state].word} at ${listed([...found.slice(0, 5).map(at), ...(more > 0 ? [`${more} more ${more === 1 ? "time" : "times"}`] : [])])}.`;
    })
    .join(" ");
}

/** The minute at which most of them start, when that is three or more. */
export function busiest(lanes: Lane<unknown>[]): { at: number; count: number } | null {
  const starts = new Map<number, number>();
  const each = (lane: Lane<unknown>, take: (at: number) => void) => lane.runs.forEach((r) => r.state !== "off" && take(r.at));
  for (const lane of lanes) if (!lane.allDay) each(lane, (at) => starts.set(at, (starts.get(at) ?? 0) + 1));
  // What runs all day is counted where others meet it, and never makes a crowd of its own.
  for (const lane of lanes) if (lane.allDay) each(lane, (at) => starts.has(at) && starts.set(at, starts.get(at)! + 1));
  const [top] = [...starts].sort((a, b) => b[1] - a[1] || a[0] - b[0]);
  return top && top[1] > 2 ? { at: top[0], count: top[1] } : null;
}

/** How many start in each hour of a day, or each 6 hours of a week. */
export function startCounts(lanes: Lane<unknown>[], span: TimelineSpan, place: (at: number) => number): number[] {
  const counts = Array.from({ length: span.days > 1 ? 28 : 24 }, () => 0);
  for (const lane of lanes) {
    if (lane.allDay) continue;
    for (const r of lane.runs) if (r.state !== "off") counts[Math.min(counts.length - 1, Math.floor(place(r.at) * counts.length))]! += 1;
  }
  return counts;
}

export type TimelineFilter = "" | "failed" | "off" | "running";

/** The lanes that hold every word of a search and pass the filter. */
export function chosenLanes<S extends { name: string; status?: { kind: string } }>(
  lanes: Lane<S>[],
  { find, only, at }: { find: string; only: TimelineFilter; at: number | null },
): Lane<S>[] {
  const words = find.toLowerCase().split(/\s+/).filter(Boolean);
  const kind = (l: Lane<S>) => l.schedule.status?.kind;
  const passes: Record<TimelineFilter, (l: Lane<S>) => boolean> = {
    "": () => true,
    failed: (l) => l.runs.some((r) => r.state === "failed"),
    off: (l) => kind(l) === "paused",
    running: (l) => kind(l) === "running" || kind(l) === "late",
  };
  return lanes.filter((l) =>
    words.every((w) => l.schedule.name.toLowerCase().includes(w))
    && passes[only](l)
    && (at === null || l.runs.some((r) => r.at === at && r.state !== "off")));
}
