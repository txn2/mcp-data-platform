import { formatBytes } from "./format";

/** A number that was not measured, or that there was nothing to measure for. */
export type Measured = number | null;

/** One step along the bottom of a chart: a day, an hour, five minutes. */
export interface ChartMoment {
  /** Tells it from the others, and keeps it chosen when new ones arrive. */
  key: string;
  /** Under the chart: "Dec 20". */
  short: string;
  /** In full: "Sunday, December 20". */
  name: string;
  /** Nothing was measured then, which is not the same as zero. */
  missing?: boolean;
  /** It is not over yet, so its numbers still grow. */
  open?: boolean;
}

export const total = (values: readonly (Measured | undefined)[]) => values.reduce<number>((a, b) => a + (b ?? 0), 0);

const oneDecimal = (n: number) => n.toFixed(1).replace(".0", "");

/** 5,020, 1.2 million, 3 billion. A rate below ten keeps two decimals. */
export function formatCount(n: number): string {
  if (Math.abs(n) >= 999.95e6) return `${oneDecimal(n / 1e9)} billion`;
  if (Math.abs(n) >= 1e6) return `${oneDecimal(n / 1e6)} million`;
  return n.toLocaleString("en-US", { maximumFractionDigits: Math.abs(n) < 10 ? 2 : 0 });
}

const TIMES: [limit: number, size: number, unit: string][] = [
  [1000, 1, "ms"],
  [60_000, 1000, "s"],
  [3_600_000, 60_000, "min"],
  [Infinity, 3_600_000, "h"],
];

/** How long something took: 44 ms, 1.2 s, 3.5 min. */
export function formatTook(ms: number): string {
  const [, size, unit] = TIMES.find(([limit]) => Math.round(ms) < limit) ?? TIMES[0]!;
  return `${size === 1 ? Math.round(ms) : oneDecimal(ms / size)} ${unit}`;
}

/** A part of a whole. It says 100% only when it is all, and never 0% for something. */
export function formatShare(part: number, whole: number): string {
  if (!whole || !part) return "0%";
  if (part === whole) return "100%";
  if (part / whole < 0.001) return "under 0.1%";
  return `${Math.min(99.9, Math.round((part / whole) * 1000) / 10)}%`;
}

/** The numbers of the lines behind a chart, from 0 to at least the largest value,
 * in steps of 1, 2 or 5 so that people can read them. */
export function ticks(largest: number, whole = false): number[] {
  if (!(largest > 0)) return [0, 1];
  const ten = 10 ** Math.floor(Math.log10(largest / 3));
  const step = ten * ([1, 2, 5, 10].find((m) => largest / (ten * m) <= 4) ?? 10);
  const size = whole ? Math.max(1, step) : step;
  const out = [0];
  while (out[out.length - 1]! < largest) out.push(Number((out.length * size).toPrecision(12)));
  return out;
}

/** The lines behind a chart of file sizes, whose steps are of 1,024. */
export function byteTicks(largest: number): number[] {
  if (!(largest > 0)) return [0, 1];
  const unit = 1024 ** Math.floor(Math.log(largest) / Math.log(1024));
  return ticks(largest / unit).map((t) => t * unit);
}

/** A byte axis says 0, not "0 B". */
export const formatBytesAxis = (n: number) => (n ? formatBytes(n) : "0");

/** The middle of one of count columns, in percent of the width. */
export const middle = (i: number, count: number) => ((i + 0.5) / count) * 100;

/** A line through the values in a 100 by 100 box. Where nothing was measured the
 * line stops: a gap is a gap, not a zero. */
export function linePath(values: readonly Measured[], top: number): string {
  let drawing = false;
  return values
    .map((v, i) => {
      if (v === null) {
        drawing = false;
        return "";
      }
      const to = `${drawing ? "L" : "M"}${middle(i, values.length).toFixed(2)} ${(100 - (v / top) * 100).toFixed(2)}`;
      drawing = true;
      return to;
    })
    .join("");
}

/** The values with nothing on either side, which a line cannot show. */
export const lonePoints = (values: readonly Measured[]): number[] =>
  values.flatMap((v, i) => (v !== null && (values[i - 1] ?? null) === null && (values[i + 1] ?? null) === null ? [i] : []));

/** Which moments get a label under the chart: as many as fit, and always the last. */
export function labelled(count: number, width: number, longest: number): number[] {
  // Letters are larger on a phone, and there the last label may stand a little to
  // the left of its place, nearer the one before it.
  const each = width < 400 ? longest * 8 + 24 : longest * 6.5 + 14;
  const room = Math.max(1, Math.min(8, Math.floor(width / each)));
  const every = Math.ceil(count / room);
  return Array.from({ length: count }, (_, i) => i).filter((i) => (count - 1 - i) % every === 0);
}

export interface Change {
  text: string;
  direction?: "up" | "down";
  /** Whether the change is good news. Unset when it is neither. */
  tone?: "ok" | "bad";
}

export interface Compared {
  value: number;
  /** The same number for the time before. null: there is nothing earlier. */
  before: Measured;
  /** Which way is good news, when one is. */
  good?: "up" | "down";
  /** What more and less are called for this number: slower and faster. */
  words?: [more: string, less: string];
  format: (n: number) => string;
}

/** The size of a change in whole percent. */
const percentOf = (more: number, before: number) => Math.round((Math.abs(more) / Math.abs(before)) * 100);

/** Why there is no change to speak of, or "". */
function unchanged(value: number, before: Measured): string {
  if (before === null) return "Nothing earlier to compare with";
  if (value === before) return "The same as before";
  if (before === 0) return "None before";
  return percentOf(value - before, before) === 0 ? "The same as before" : "";
}

function sayChange(percent: number, before: string, few: boolean, word: string): string {
  // From 2 to 9 is 350% more, which says less than both numbers do.
  if (percent > 100 && few) return `It was ${before} before`;
  return `${percent > 999 ? "much" : `${percent}%`} ${word}`;
}

/** How a figure differs from the time before, in words. */
export function compare({ value, before, good, words = ["more", "less"], format }: Compared): Change {
  const same = unchanged(value, before);
  if (same || before === null) return { text: same };
  const direction = value > before ? "up" : "down";
  const tone = good && (direction === good ? "ok" : "bad");
  return { text: sayChange(percentOf(value - before, before), format(before), Math.abs(before) < 20, words[direction === "up" ? 0 : 1]), direction, tone };
}

export const WEEKDAYS = ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"] as const;

/** 12 AM, 3 PM. 24 is the end of the day. */
export const hourName = (h: number) => `${h % 12 || 12} ${h % 24 < 12 ? "AM" : "PM"}`;

export interface WeekCell {
  day: number;
  /** Its first hour, and how many hours it holds. */
  hour: number;
  hours: number;
  /** "Monday, 9 AM to 10 AM" */
  name: string;
  /** null: not measured. undefined: that hour has not come yet. */
  value: Measured | undefined;
}

/** A week of 168 hours, Monday first, as cells of some hours each. */
export function weekCells(values: readonly (Measured | undefined)[], hours: number): WeekCell[] {
  return WEEKDAYS.flatMap((weekday, day) =>
    Array.from({ length: 24 / hours }, (_, x) => {
      const hour = x * hours;
      const part = values.slice(day * 24 + hour, day * 24 + hour + hours);
      const known = part.filter((v) => v !== undefined);
      let value: WeekCell["value"];
      if (known.some((v) => v !== null)) value = total(known);
      else if (known.length > 0) value = null;
      return { day, hour, hours, value, name: `${weekday}, ${hourName(hour)} to ${hourName(hour + hours)}` };
    }),
  );
}

/** How dark a cell is, from 0 for none to 5 for the busiest. */
export const level = (value: number, most: number) => (value === 0 ? 0 : Math.min(5, Math.ceil((value / Math.max(1, most)) * 5)));
