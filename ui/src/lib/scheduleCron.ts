// What a cron expression means: which values it holds, what is wrong with it,
// and the moments it names on the clock of one time zone (#3288). It follows
// the server's parser (robfig/cron), because the server starts the runs and
// this only says when they will be.
import { wallClock } from "./zonedTime";

export const DAY = 86_400_000;
const HOUR = 3_600_000;
const MINUTE = 60_000;

export const DAY_NAMES = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
export const MONTH_NAMES = [
  "January", "February", "March", "April", "May", "June",
  "July", "August", "September", "October", "November", "December",
];

/** One of the five parts of an expression. */
export interface CronPart {
  values: number[];
  /** Written as *, which leaves the other day part to decide alone. */
  star: boolean;
  /** The N of a part written as "every N", or 0. */
  step: number;
  /** The last day of the month, whichever it is. */
  last?: true;
}

export interface CronTimes {
  minute: CronPart;
  hour: CronPart;
  day: CronPart;
  month: CronPart;
  weekday: CronPart;
}

/** Times on a clock, or a number of minutes counted from when it was saved. */
export type Cron = CronTimes | { every: number };
export type CronError = { error: string };

export const isEvery = (cron: Cron): cron is { every: number } => "every" in cron;

interface PartRule {
  name: string;
  low: number;
  high: number;
  hint: string;
  words?: string[];
}

const short = (names: string[]) => names.map((n) => n.slice(0, 3).toUpperCase());
const MINUTE_RULE: PartRule = { name: "minute", low: 0, high: 59, hint: "0 to 59, or */15 for every 15 minutes" };
const HOUR_RULE: PartRule = { name: "hour", low: 0, high: 23, hint: "0 to 23, or */6 for every 6 hours" };
const DAY_RULE: PartRule = { name: "day of the month", low: 1, high: 31, hint: "1 to 31, or * for every day" };
const MONTH_RULE: PartRule = { name: "month", low: 1, high: 12, hint: "1 to 12, or * for every month", words: short(MONTH_NAMES) };
const WEEKDAY_RULE: PartRule = { name: "day of the week", low: 0, high: 6, hint: "0 to 6 with 0 for Sunday, or MON-FRI", words: short(DAY_NAMES) };

const WORDS: Record<string, string> = {
  "@hourly": "0 * * * *",
  "@daily": "0 0 * * *",
  "@midnight": "0 0 * * *",
  "@weekly": "0 0 * * 0",
  "@monthly": "0 0 1 * *",
  "@yearly": "0 0 1 1 *",
  "@annually": "0 0 1 1 *",
};

function valueOf(text: string, rule: PartRule): number {
  const word = rule.words?.indexOf(text.toUpperCase()) ?? -1;
  if (word >= 0) return word + rule.low;
  return /^\d+$/.test(text) ? Number(text) : NaN;
}

function outside(n: number, rule: PartRule): string {
  const sunday = rule === WEEKDAY_RULE && n === 7 ? " Sunday is 0." : "";
  return `The ${rule.name} is ${n}. It goes from ${rule.low} to ${rule.high}.${sunday}`;
}

function endsOf(first: string, second: string | undefined, stepped: boolean, rule: PartRule): { from: number; to: number } {
  if (first === "*" || first === "?") return { from: rule.low, to: rule.high };
  const from = valueOf(first, rule);
  if (second !== undefined) return { from, to: valueOf(second, rule) };
  return { from, to: stepped ? rule.high : from };
}

/** The first and last value of one item of a list, and its step. */
function rangeOf(item: string, rule: PartRule): { from: number; to: number; step: number } | CronError {
  const unknown = { error: `“${item}” is not a valid ${rule.name}. Use ${rule.hint}.` };
  const m = /^(\*|\?|[a-z0-9]+)(?:-([a-z0-9]+))?(?:\/(\d+))?$/i.exec(item);
  if (!m) return unknown;
  const [, first = "", second, step] = m;
  const { from, to } = endsOf(first, second, step !== undefined, rule);
  if (Number.isNaN(from) || Number.isNaN(to)) return unknown;
  const wrong = [from, to].find((n) => n < rule.low || n > rule.high);
  if (wrong !== undefined) return { error: outside(wrong, rule) };
  return { from, to, step: Number(step ?? 1) };
}

function readPart(text: string, rule: PartRule): CronPart | CronError {
  const values = new Set<number>();
  for (const item of text.split(",")) {
    const range = rangeOf(item || text, rule);
    if ("error" in range) return range;
    const { from, to, step } = range;
    if (from > to) return { error: `The ${rule.name} goes from ${from} back to ${to}. Enter the smaller one first.` };
    if (step === 0) return { error: `The step of the ${rule.name} is 0. It has to be 1 or more.` };
    for (let n = from; n <= to; n += step) values.add(n);
  }
  return {
    values: [...values].sort((a, b) => a - b),
    star: text.split(",").some((x) => /^[*?](\/0*1)?$/.test(x)),
    step: Number(/^[*?]\/(\d+)$/.exec(text)?.[1] ?? 0),
  };
}

function readEvery(text: string): Cron | CronError | null {
  const m = /^@every\s+(?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s)?$/.exec(text);
  if (!m || !(m[1] || m[2] || m[3])) return null;
  const minutes = Number(m[1] ?? 0) * 60 + Number(m[2] ?? 0) + Number(m[3] ?? 0) / 60;
  return minutes >= 1 ? { every: minutes } : { error: "The minimum interval is one minute." };
}

const LAST: CronPart = { values: [], star: false, step: 0, last: true };

export interface CronOptions {
  /** The server takes L for the last day of a month. */
  lastDay?: boolean;
}

function readParts(text: string, { lastDay }: CronOptions): Cron | CronError {
  const parts = text.split(/\s+/);
  if (parts.length !== 5) {
    return { error: `The expression has ${parts.length === 1 ? "1 part" : `${parts.length} parts`}, but needs 5: minute, hour, day of the month, month, day of the week.` };
  }
  const [mi, h, d, mo, w] = parts as [string, string, string, string, string];
  const day = lastDay && d === "L" ? LAST : readPart(d, DAY_RULE);
  const read = [readPart(mi, MINUTE_RULE), readPart(h, HOUR_RULE), day, readPart(mo, MONTH_RULE), readPart(w, WEEKDAY_RULE)];
  const wrong = read.find((p) => "error" in p);
  if (wrong) return wrong as CronError;
  const [minute, hour, dayPart, month, weekday] = read as [CronPart, CronPart, CronPart, CronPart, CronPart];
  return { minute, hour, day: dayPart, month, weekday };
}

/** Reads an expression, or says which part of it is wrong and what it may be. */
export function readCron(text: string, options: CronOptions = {}): Cron | CronError {
  const spec = text.trim();
  if (!spec) return { error: "Enter an expression, such as 0 8 * * 1-5." };
  if (/^(CRON_)?TZ=/.test(spec)) return { error: "Remove the time zone. Use the time zone field instead." };
  if (!spec.startsWith("@")) return readParts(spec, options);
  const known = WORDS[spec];
  if (known) return readParts(known, options);
  return readEvery(spec) ?? { error: `${spec} is not supported. Use @hourly, @daily, @weekly, @monthly, @yearly, or @every 30m.` };
}

// ---- moments ----

/** How far the zone's clock is ahead of UTC at a moment, in whole minutes. */
function offsetAt(zone: string, at: number): number {
  const w = wallClock(new Date(at), zone);
  return Date.UTC(w.year, w.month, w.day, w.hour, w.minute) - Math.floor(at / MINUTE) * MINUTE;
}

/** What a clock in the zone shows at a moment, written as if it were UTC. */
export const wallAt = (at: number, zone: string): number => at + offsetAt(zone, at);

/** The day a clock in the zone shows, counted from 1970. */
export const dayNumber = (at: number, zone: string): number => Math.floor(wallAt(at, zone) / DAY);

/** The moments a clock in the zone shows a time: none on the night it goes
 * forward over it, two on the night it goes back. */
export function momentsOf(wall: number, zone: string): number[] {
  const offsets = new Set([offsetAt(zone, wall - DAY), offsetAt(zone, wall + DAY)]);
  return [...offsets].map((o) => wall - o).filter((at) => at + offsetAt(zone, at) === wall).sort((a, b) => a - b);
}

/** Midnight at the start of a day, or the first moment of a day without one. */
export const startOfDay = (day: number, zone: string): number => momentsOf(day * DAY, zone)[0] ?? momentsOf(day * DAY + HOUR, zone)[0] ?? day * DAY;

const lastOfMonth = (d: Date) => new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + 1, 0)).getUTCDate();

/** Whether it runs at all on a day. With both a day of the month and a day of
 * the week, either one is enough. */
export function runsOnDay(cron: CronTimes, day: number): boolean {
  const d = new Date(day * DAY);
  if (!cron.month.values.includes(d.getUTCMonth() + 1)) return false;
  const byDate = cron.day.last ? d.getUTCDate() === lastOfMonth(d) : cron.day.values.includes(d.getUTCDate());
  const byWeekday = cron.weekday.values.includes(d.getUTCDay());
  return cron.day.star || cron.weekday.star ? byDate && byWeekday : byDate || byWeekday;
}

export interface Run {
  at: number;
  /** The clock shows this time twice that night, and this is the first or second. */
  turn?: 1 | 2;
}

function runsOfDay(cron: CronTimes, zone: string, day: number): Run[] {
  if (!runsOnDay(cron, day)) return [];
  const midnight = day * DAY;
  const before = offsetAt(zone, midnight - DAY / 2);
  const steady = before === offsetAt(zone, midnight + 1.5 * DAY);
  const runs: Run[] = [];
  for (const h of cron.hour.values) {
    for (const m of cron.minute.values) {
      const wall = midnight + h * HOUR + m * MINUTE;
      const at = steady ? [wall - before] : momentsOf(wall, zone);
      if (at.length === 2) runs.push({ at: at[0]!, turn: 1 }, { at: at[1]!, turn: 2 });
      else runs.push(...at.map((t) => ({ at: t })));
    }
  }
  return runs.sort((a, b) => a.at - b.at);
}

/** The next runs after a moment. Empty when no year has the day it names. */
export function nextRuns(cron: Cron, zone: string, from: number, count: number): Run[] {
  if (isEvery(cron)) return Array.from({ length: count }, (_, i) => ({ at: from + (i + 1) * cron.every * MINUTE }));
  const found: Run[] = [];
  const first = dayNumber(from, zone);
  // February 29 comes every 4 years, except in a year such as 2100.
  let end = first + 8 * 366;
  for (let day = first; day < end && found.length < count; day++) {
    const runs = runsOfDay(cron, zone, day).filter((r) => r.at > from);
    if (runs.length) end = day + 8 * 366;
    found.push(...runs.slice(0, count - found.length));
  }
  return found;
}

/** Every run from one moment up to another. */
export function runsBetween(cron: CronTimes, zone: string, from: number, to: number): Run[] {
  const found: Run[] = [];
  for (let day = dayNumber(from, zone); day <= dayNumber(to, zone); day++) {
    found.push(...runsOfDay(cron, zone, day).filter((r) => r.at >= from && r.at < to));
  }
  return found;
}

export interface ClockChange {
  day: number;
  forward: boolean;
  /** What the clock showed when it was changed, written as if it were UTC. */
  wall: number;
}

/** The minute between two moments at which the zone's clock changes. */
function changeBetween(zone: string, from: number, to: number): number {
  let [low, high] = [from, to];
  const before = offsetAt(zone, low);
  while (high - low > MINUTE) {
    const middle = Math.floor((low + high) / 2 / MINUTE) * MINUTE;
    if (offsetAt(zone, middle) === before) low = middle;
    else high = middle;
  }
  return high + before;
}

/** The nights in a stretch of days when the zone's clocks change. */
export function clockChanges(zone: string, from: number, days: number): ClockChange[] {
  const found: ClockChange[] = [];
  let before = offsetAt(zone, from * DAY - offsetAt(zone, from * DAY));
  for (let day = from; day < from + days; day++) {
    const next = (day + 1) * DAY;
    const after = offsetAt(zone, next - offsetAt(zone, next));
    if (after !== before) found.push({ day, forward: after > before, wall: changeBetween(zone, day * DAY - before, next - after) });
    before = after;
  }
  return found;
}
