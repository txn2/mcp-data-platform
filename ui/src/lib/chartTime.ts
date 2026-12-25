import type { ChartMoment } from "./chart";

export type RangeKey = "1h" | "6h" | "24h" | "7d" | "30d" | "90d" | "180d";

/** What a page of figures is about: a time that ends now, or days of one's own. */
export type TimeRange = { key: RangeKey } | { key: "own"; from: string; to: string };

/** On a button, on a phone's narrower button, and after "Compared with the". */
export const RANGES: Record<RangeKey, { label: string; short: string; before: string }> = {
  "1h": { label: "1 hour", short: "1 h", before: "hour" },
  "6h": { label: "6 hours", short: "6 h", before: "6 hours" },
  "24h": { label: "24 hours", short: "24 h", before: "24 hours" },
  "7d": { label: "7 days", short: "7 d", before: "7 days" },
  "30d": { label: "30 days", short: "30 d", before: "30 days" },
  "90d": { label: "90 days", short: "90 d", before: "90 days" },
  "180d": { label: "180 days", short: "180 d", before: "180 days" },
};

const DAY = 86_400_000;
const at = (day: string) => Date.parse(`${day}T00:00:00Z`);

/** The day so many days after another, as YYYY-MM-DD. */
export const dayAfter = (day: string, days: number) => new Date(at(day) + days * DAY).toISOString().slice(0, 10);

/** How many days there are from one to another, both counted. */
export const daysBetween = (from: string, to: string) => Math.round((at(to) - at(from)) / DAY) + 1;

/** "Dec 20", with the year when it is not this one. */
export function sayDay(day: string, today: string): string {
  const year = day.slice(0, 4) === today.slice(0, 4) ? undefined : ("numeric" as const);
  return new Date(at(day)).toLocaleDateString("en-US", { timeZone: "UTC", month: "short", day: "numeric", year });
}

/** What a range is called above a chart: "Last 7 days", "Dec 3 to Dec 9". */
export function sayRange(range: TimeRange, today: string): string {
  if (range.key !== "own") return `Last ${range.key === "1h" ? "hour" : RANGES[range.key].label}`;
  const { from, to } = range;
  return from === to ? sayDay(from, today) : `${sayDay(from, today)} to ${sayDay(to, today)}`;
}

/** What the figures of a range are compared with. */
export function sayBefore(range: TimeRange): string {
  if (range.key !== "own") return `Compared with the ${RANGES[range.key].before} before`;
  const days = daysBetween(range.from, range.to);
  return `Compared with the ${days === 1 ? "day" : `${days} days`} before`;
}

export interface DayLimits {
  today: string;
  /** The most days that can be shown at once. */
  longest: number;
  /** How many days back there is anything to show. */
  keeps?: number;
}

const FUTURE = "These days have not come yet. Choose days up to today.";

/** What is wrong with the first day of one's own dates, or "". */
export function checkFrom(from: string, { today, keeps }: DayLimits): string {
  if (from > today) return FUTURE;
  if (keeps !== undefined && daysBetween(from, today) > keeps) {
    return `There is nothing older than ${keeps} days. Choose days from ${sayDay(dayAfter(today, 1 - keeps), today)} on.`;
  }
  return "";
}

/** What is wrong with the last day, or "". */
export function checkTo(from: string, to: string, { today, longest }: DayLimits): string {
  if (to > today) return FUTURE;
  if (from && to < from) return "The last day is before the first. Swap them, or choose a later one.";
  const days = from ? daysBetween(from, to) : 0;
  return days > longest ? `That is ${days.toLocaleString("en-US")} days. Choose ${longest} or fewer.` : "";
}

const NAMED_STEPS: Record<number, string> = { 5: "five minutes", 60: "hour", 1440: "day", 10080: "week" };

/** What the time between two moments is called: "day", "15 minutes". */
export function stepName(ms: number): string {
  const minutes = Math.round(ms / 60_000);
  return NAMED_STEPS[minutes] ?? (minutes % 60 === 0 ? `${minutes / 60} hours` : minutes === 1 ? "minute" : `${minutes} minutes`);
}

const isMany = (step: string) => /(minutes|hours)$/.test(step);

/** "The last day is not over yet." */
export const stillOpen = (step: string) => `The last ${step} ${isMany(step) ? "are" : "is"} not over yet.`;

/** What each bar or point stands for: "For each day", "For every 15 minutes". */
export const forEach = (step: string) => `For ${isMany(step) ? "every" : "each"} ${step}`;

/** "The next day", "The 15 minutes before". */
export const nextOne = (step: string) => `The next ${step}`;
export const oneBefore = (step: string) => `The ${step} before`;

/** The names of a chart's moments from when each starts, in the reader's time. */
export function momentsFrom(starts: readonly string[], now = Date.now()): { moments: ChartMoment[]; step: string } {
  const times = starts.map((s) => Date.parse(s));
  // The smallest step, since a moment without numbers may be left out.
  const gaps = times.slice(1).map((t, i) => t - times[i]!).filter((g) => g > 0);
  const size = gaps.length > 0 ? Math.min(...gaps) : 3_600_000;
  // A day the clocks change is an hour shorter or longer than others.
  const daily = size >= 23 * 3_600_000;
  const span = (times[times.length - 1] ?? 0) - (times[0] ?? 0);
  const moments = times.map((t, i): ChartMoment => {
    const d = new Date(t);
    const date = d.toLocaleDateString("en-US", { month: "short", day: "numeric" });
    const clock = d.toLocaleTimeString("en-US", { hour: "numeric", ...(size % 3_600_000 ? { minute: "2-digit" } : {}) });
    const weekday = d.toLocaleDateString("en-US", { weekday: "long", month: "long", day: "numeric" });
    return {
      key: starts[i]!,
      short: daily || span > 2 * DAY ? date : clock,
      name: daily ? weekday : `${weekday}, ${clock}`,
      open: i === times.length - 1 && t <= now && t + size > now,
    };
  });
  return { moments, step: stepName(daily ? DAY : size) };
}
