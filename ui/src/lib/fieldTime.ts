// A date and a time as a form holds them (#3269): the wall time of one zone,
// "2026-12-24T09:00", as a datetime-local input gives it.
import { wallClock, zonedInstant } from "./zonedTime";

export const homeZone = (): string => Intl.DateTimeFormat().resolvedOptions().timeZone;

export const zoneName = (zone: string): string => (zone.split("/").pop() ?? zone).replace(/_/g, " ");

const two = (n: number) => String(n).padStart(2, "0");

/** What a clock in the zone shows at a moment, as a datetime-local value. */
export function wallTime(at: Date, zone: string): string {
  const w = wallClock(at, zone);
  return `${w.year}-${two(w.month + 1)}-${two(w.day)}T${two(w.hour)}:${two(w.minute)}`;
}

export interface Moment {
  at: Date;
  /** The clocks go forward over this time, so no clock in the zone shows it. */
  skipped: boolean;
  /** The clocks go back over it, so it comes twice. `at` is the first. */
  twice: boolean;
}

const HOUR = 3_600_000;

/** The moment a clock in the zone shows a wall time. Null for a value that is
 * not a date and a time. */
export function momentOf(value: string, zone: string): Moment | null {
  const m = /^(\d{4})-(\d\d)-(\d\d)T(\d\d):(\d\d)/.exec(value);
  if (!m) return null;
  const [year, month, day, hour, minute] = m.slice(1).map(Number) as [number, number, number, number, number];
  const at = zonedInstant(zone, { year, month: month - 1, day, hour, minute });
  const wall = value.slice(0, 16);
  return {
    at,
    skipped: wallTime(at, zone) !== wall,
    twice: wallTime(new Date(at.getTime() + HOUR), zone) === wall,
  };
}

const WHOLE: Intl.DateTimeFormatOptions = { weekday: "long", month: "long", day: "numeric", year: "numeric", hour: "numeric", minute: "2-digit" };
const SHORT: Intl.DateTimeFormatOptions = { weekday: "short", hour: "numeric", minute: "2-digit" };

/** The moment in words, with what it is where the reader is when that differs. */
export function sayMoment(m: Moment, zone: string, home: string = homeZone()): string {
  const there = `${m.at.toLocaleString("en-US", { ...WHOLE, timeZone: zone })} in ${zoneName(zone)}`;
  const here = wallTime(m.at, zone) === wallTime(m.at, home) ? "" : `. That is ${m.at.toLocaleString("en-US", { ...SHORT, timeZone: home })} in your time zone`;
  return `${there}${here}.${m.twice ? " This time occurs twice because of daylight saving time. The first one is used." : ""}`;
}
