// What a person chose in the schedule field, as the expression it stands for,
// and an expression as the choice it can be shown as (#3288).
import { isEvery, MONTH_NAMES, nextRuns, readCron, runsOnDay, type CronOptions, type Cron, type CronPart, type CronTimes } from "./scheduleCron";
import { timeText } from "./scheduleWords";

export type ScheduleKind = "minutes" | "hours" | "days" | "months" | "cron";
export type MonthRhythm = "1" | "3" | "6";

export const MINUTE_STEPS = [5, 10, 15, 20, 30];
export const HOUR_STEPS = [1, 2, 3, 4, 6, 8, 12];
export const MAX_TIMES = 6;
const MONTHS: Record<MonthRhythm, string> = { "1": "*", "3": "1,4,7,10", "6": "1,7" };

export interface ScheduleChoice {
  kind: ScheduleKind;
  everyMinutes: number;
  everyHours: number;
  /** As typed: the minutes past the hour. */
  minute: string;
  /** As typed: the times of a day. */
  times: string[];
  days: number[];
  date: number | "last";
  months: MonthRhythm;
  cron: string;
  /** An expression typed earlier, and the choice it was turned into. Going back
   * to it unchanged brings back the words the person typed. */
  typed?: { text: string; as: string };
}

export type ChoicePart = "minute" | "days" | "times" | "cron";
export type ChosenCron = { cron: string } | { error: string; part: ChoicePart; index?: number };

/** What a new schedule starts from. */
export const NEW_SCHEDULE = "0 8 * * 1-5";

export const newChoice = (): ScheduleChoice => ({
  kind: "days", everyMinutes: 15, everyHours: 6, minute: "0", times: ["8:00 AM"], days: [1, 2, 3, 4, 5], date: 1, months: "1", cron: NEW_SCHEDULE,
});

/** Reads a typed time: 8, 8:30, 8am, 20:00. */
export function readTime(text: string): [hour: number, minute: number] | null {
  const m = /^(\d{1,2})(?::?(\d{2}))?\s*(a|p|am|pm)?$/.exec(text.trim().toLowerCase().replace(/\./g, ""));
  if (!m) return null;
  const hour = Number(m[1]);
  const minute = Number(m[2] ?? 0);
  if (minute > 59) return null;
  if (!m[3]) return hour > 23 ? null : [hour, minute];
  if (hour < 1 || hour > 12) return null;
  return [(hour % 12) + (m[3].startsWith("p") ? 12 : 0), minute];
}

function timesOf(times: string[]): { hours: string; minute: number } | Extract<ChosenCron, { error: string }> {
  const read = times.map(readTime);
  const bad = read.findIndex((t) => !t);
  if (bad >= 0) {
    const typed = times[bad]!.trim();
    return { part: "times", index: bad, error: typed ? `“${typed}” is not a valid time. Enter a time, such as 8:00 AM or 20:00.` : "Enter a time, such as 8:00 AM." };
  }
  const known = read as [number, number][];
  const minute = known[0]![1];
  const other = known.findIndex(([, m]) => m !== minute);
  if (other > 0) {
    const past = `:${String(minute).padStart(2, "0")}`;
    return { part: "times", index: other, error: `All times of a schedule must have the same minutes, here ${past}. Add another schedule for ${timeText(...known[other]!)}.` };
  }
  return { minute, hours: [...new Set(known.map(([h]) => h))].sort((a, b) => a - b).join(",") };
}

function hourly(c: ScheduleChoice): ChosenCron {
  const typed = c.minute.trim();
  if (!/^\d{1,2}$/.test(typed) || Number(typed) > 59) return { part: "minute", error: "Enter the minutes past the hour, from 0 to 59." };
  return { cron: `${Number(typed)} ${c.everyHours === 1 ? "*" : `*/${c.everyHours}`} * * *` };
}

function typedCron(text: string, options: CronOptions): ChosenCron {
  const read = readCron(text, options);
  if ("error" in read) return { part: "cron", error: read.error };
  // Any 8 years hold every day a year can have.
  if (!nextRuns(read, "UTC", 0, 1).length) return { part: "cron", error: "The schedule would never run, because this date does not exist." };
  return { cron: text.trim() };
}

function weekdayList(days: number[]): string {
  if (days.length === 7) return "*";
  const list = days.join();
  return list === "1,2,3,4,5" ? "1-5" : list;
}

/** The expression a choice stands for, or what is missing in it. */
export function cronOf(c: ScheduleChoice, options: CronOptions = {}): ChosenCron {
  if (c.kind === "minutes") return { cron: `*/${c.everyMinutes} * * * *` };
  if (c.kind === "hours") return hourly(c);
  if (c.kind === "cron") return typedCron(c.cron, options);
  if (c.kind === "days" && !c.days.length) return { part: "days", error: "Select at least one day." };
  const at = timesOf(c.times);
  if ("error" in at) return at;
  if (c.kind === "days") return { cron: `${at.minute} ${at.hours} * * ${weekdayList(c.days)}` };
  return { cron: `${at.minute} ${at.hours} ${c.date === "last" ? "L" : c.date} ${MONTHS[c.months]} *` };
}

const single = (p: CronPart) => (p.values.length === 1 ? p.values[0]! : null);

function rhythm({ minute, hour }: CronTimes): Partial<ScheduleChoice> | null {
  if (hour.star && MINUTE_STEPS.includes(minute.step)) return { kind: "minutes", everyMinutes: minute.step };
  const past = single(minute);
  const step = hour.star ? 1 : hour.step;
  return past !== null && HOUR_STEPS.includes(step) ? { kind: "hours", everyHours: step, minute: String(past) } : null;
}

function monthRhythm(month: CronPart): MonthRhythm | null {
  if (month.star) return "1";
  const list = month.values.join();
  return (["3", "6"] as const).find((k) => MONTHS[k] === list) ?? null;
}

function monthly({ day, month, weekday }: CronTimes, times: string[]): Partial<ScheduleChoice> | null {
  const date = day.last ? "last" : single(day);
  const months = monthRhythm(month);
  if (date === null || months === null || !weekday.star) return null;
  return { kind: "months", times, date, months };
}

function chosen(cron: CronTimes): Partial<ScheduleChoice> | null {
  const { minute, hour, day, month, weekday } = cron;
  const daily = day.star && month.star;
  const repeats = daily && weekday.star ? rhythm(cron) : null;
  if (repeats) return repeats;
  const past = single(minute);
  if (past === null || hour.values.length > MAX_TIMES) return null;
  const times = hour.values.map((h) => timeText(h, past));
  return daily ? { kind: "days", times, days: weekday.values } : monthly(cron, times);
}

/** An expression as the ordinary choice it is, or as an expression. */
export function choiceOf(cron: string, options: CronOptions = {}): ScheduleChoice {
  const base: ScheduleChoice = { ...newChoice(), cron, kind: "cron" };
  // A word such as @daily stays as it was typed.
  if (cron.trim().startsWith("@")) return base;
  const read = readCron(cron, options);
  if ("error" in read || isEvery(read)) return base;
  return { ...base, ...chosen(read) };
}

const mark = (c: ScheduleChoice, options: CronOptions) => JSON.stringify([c.kind, cronOf(c, options)]);

/** The expression a person typed, while nothing has changed since. */
const typedText = (c: ScheduleChoice, options: CronOptions): string | undefined =>
  c.typed && c.typed.as === mark(c, options) ? c.typed.text : undefined;

/** Another way of choosing, starting from what is chosen now. */
export function withKind(c: ScheduleChoice, kind: ScheduleKind, options: CronOptions = {}): ScheduleChoice {
  if (c.kind === kind) return c;
  return kind === "cron" ? asCron(c, options) : asChoice(c, kind, options);
}

function asCron(c: ScheduleChoice, options: CronOptions): ScheduleChoice {
  const now = cronOf(c, options);
  return { ...c, kind: "cron", cron: typedText(c, options) ?? ("cron" in now ? now.cron : c.cron) };
}

function asChoice(c: ScheduleChoice, kind: ScheduleKind, options: CronOptions): ScheduleChoice {
  if (c.kind === "cron") {
    const now = cronOf(c, options);
    const read = "cron" in now ? choiceOf(now.cron, options) : c;
    const next = { ...(read.kind === kind ? read : c), kind, cron: c.cron };
    return { ...next, typed: { text: c.cron, as: mark(next, options) } };
  }
  const next = { ...c, kind };
  const text = typedText(c, options);
  return text === undefined ? next : { ...next, typed: { text, as: mark(next, options) } };
}

/** The months of a rhythm that do not have the chosen day. */
export function monthsWithout(date: number | "last", months: MonthRhythm): string[] {
  if (date === "last" || date <= 28) return [];
  const all = MONTHS[months] === "*" ? MONTH_NAMES.map((_, i) => i + 1) : MONTHS[months].split(",").map(Number);
  // 2027 is a year without a February 29.
  return all.filter((m) => new Date(Date.UTC(2027, m, 0)).getUTCDate() < date).map((m) => MONTH_NAMES[m - 1]!);
}

const clock = (c: Cron) => isEvery(c) ? `every ${c.every}` : `${c.minute.values.join()} ${c.hour.values.join()}`;

/** Whether two expressions run at the same times, however each is written. */
export function sameTimes(a: string, b: string, options: CronOptions = {}): boolean {
  if (a.trim() === b.trim()) return true;
  const [x, y] = [readCron(a, options), readCron(b, options)];
  if ("error" in x || "error" in y) return false;
  if (clock(x) !== clock(y)) return false;
  if (isEvery(x) || isEvery(y)) return true;
  // Any 28 years hold every date on every day of the week.
  for (let day = 0; day < 28 * 366; day++) if (runsOnDay(x, day) !== runsOnDay(y, day)) return false;
  return true;
}
