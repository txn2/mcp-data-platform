import { sayMonthOf, sayShortDate, sayWeekday, sayWeekdayShort } from "@/lib/values";

// The days of the calendar. Each is a text such as "2026-12-27": a due date is
// that day for everyone, so no time zone has a part in it. Only which day is
// today comes from the reader's clock.

export type Start = "mon" | "sun";
export type Span = "month" | "week";

const DAY = 86_400_000;

export const addDays = (day: string, n: number): string => new Date(Date.parse(day) + n * DAY).toISOString().slice(0, 10);

/** The day as a moment of the reader's own, to be said: noon, which no change of the clocks moves to another day. */
const noon = (day: string) => new Date(`${day}T12:00:00`);

export const sayHeading = (day: string) => sayWeekdayShort(noon(day));
/** "Today, Sunday, December 27". */
export const sayFullDay = (day: string, today: string) => (day === today ? "Today, " : "") + sayWeekday(noon(day));

const monthOf = (day: string) => day.slice(0, 7);
const firstOf = (day: string) => `${monthOf(day)}-01`;
const nextMonth = (day: string) => firstOf(addDays(firstOf(day), 31));
const weekOf = (day: string, start: Start) => addDays(day, -((new Date(day).getUTCDay() - (start === "sun" ? 0 : 1) + 7) % 7));

const run = (from: string, n: number) => Array.from({ length: n }, (_, i) => addDays(from, i));

/** The days shown around one: its week, or the whole weeks of its month. */
export function daysShown(at: string, span: Span, start: Start): string[] {
  if (span === "week") return run(weekOf(at, start), 7);
  const from = weekOf(firstOf(at), start);
  const last = addDays(nextMonth(at), -1);
  return run(from, (Date.parse(addDays(weekOf(last, start), 7)) - Date.parse(from)) / DAY);
}

export const inMonthOf = (day: string, at: string) => monthOf(day) === monthOf(at);

/** The day that is chosen by going on or back: the first of a month, or the same day of a week. */
export function step(at: string, span: Span, by: 1 | -1): string {
  if (span === "week") return addDays(at, 7 * by);
  return by > 0 ? nextMonth(at) : firstOf(addDays(firstOf(at), -1));
}

/** "December 2026", or "Dec 21 to Dec 27". */
export function sayShown(at: string, days: string[], span: Span): string {
  if (span === "month") return sayMonthOf(noon(at));
  return [days[0]!, days[6]!].map((d) => sayShortDate(noon(d), noon(d))).join(" to ");
}

export const LIST_DAYS = 14;
/** The next 14 days, today with them. */
export const daysAhead = (today: string) => run(today, LIST_DAYS);

const KEYS: Record<string, number> = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 };
/** The day an arrow key goes to. */
export const dayByKey = (key: string, at: string): string | undefined => (key in KEYS ? addDays(at, KEYS[key]!) : undefined);
