// How the portal writes a moment, a length of time and a number (#3278).

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

export const plural = (n: number, one: string, many = `${one}s`): string => `${n.toLocaleString("en-US")} ${n === 1 ? one : many}`;

const midnight = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();

function soon(far: number, past: boolean): string {
  if (far < MINUTE) return past ? "just now" : "in a moment";
  const long = far < HOUR ? `${Math.floor(far / MINUTE)} min` : plural(Math.floor(far / HOUR), "hour");
  return past ? `${long} ago` : `in ${long}`;
}

function nearDay(days: number): string {
  if (days === 1) return "yesterday";
  if (days === -1) return "tomorrow";
  return days > 0 ? `${days} days ago` : `in ${-days} days`;
}

/** "3 min ago", "yesterday", "Dec 3". How long ago for a week, then the day. */
export function sayWhen(at: Date, now: Date = new Date()): string {
  const gone = now.getTime() - at.getTime();
  const far = Math.abs(gone);
  // Rounded, since a day the clocks change is 23 or 25 hours long.
  const days = Math.round((midnight(now) - midnight(at)) / DAY);
  if (days === 0 || far < 6 * HOUR) return soon(far, gone >= 0);
  if (Math.abs(days) <= 7) return nearDay(days);
  return sayShortDate(at, now);
}

/** "in 19 days", "tomorrow", "in 5 hours", for an end that is near enough to count the days. */
export function sayTimeTo(at: Date, now: Date = new Date()): string {
  const days = Math.round((midnight(at) - midnight(now)) / DAY);
  return days > 1 ? `in ${plural(days, "day")}` : sayWhen(at, now);
}

/** "Dec 3", with the year when it is another one. */
export function sayShortDate(at: Date, now: Date = new Date()): string {
  return at.toLocaleDateString("en-US", { month: "short", day: "numeric", ...(at.getFullYear() === now.getFullYear() ? {} : { year: "numeric" }) });
}

/** "Dec 3, 2026", for a day that is the value itself. */
export const sayDayAndYear = (at: Date): string => at.toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric" });

/** "Dec 26", for a month of a year. */
export const sayMonth = (at: Date): string => at.toLocaleDateString("en-US", { month: "short", year: "2-digit" });

/** "December", for the month it is now. */
export const sayMonthAlone = (at: Date): string => at.toLocaleDateString("en-US", { month: "long" });

/** "January 2028", for a month in a sentence. */
export const sayMonthOf = (at: Date): string => at.toLocaleDateString("en-US", { month: "long", year: "numeric" });

/** "December 3", for a sentence. */
export function sayDate(at: Date, now: Date = new Date()): string {
  return at.toLocaleDateString("en-US", { month: "long", day: "numeric", year: at.getFullYear() === now.getFullYear() ? undefined : "numeric" });
}

/** "Monday", for a day of this week. */
export const sayWeekdayAlone = (at: Date): string => at.toLocaleDateString("en-US", { weekday: "long" });

/** "Monday, March 1", for a day in the near future. */
export const sayWeekday = (at: Date): string => at.toLocaleDateString("en-US", { weekday: "long", month: "long", day: "numeric" });

/** "Mon", above the days of a calendar. */
export const sayWeekdayShort = (at: Date): string => at.toLocaleDateString("en-US", { weekday: "short" });

/** "December 3, 3:18 PM", where the minute matters. */
export const sayDateAndHour = (at: Date, now?: Date): string => `${sayDate(at, now)}, ${sayHour(at)}`;

/** "3:14 PM" */
export const sayHour = (at: Date): string => at.toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" });

/** The whole moment, with the reader's own time zone. */
export function sayMomentInFull(at: Date): string {
  const zone = new Intl.DateTimeFormat("en-US", { timeZoneName: "longGeneric" }).formatToParts(at).find((p) => p.type === "timeZoneName")?.value;
  const day = at.toLocaleDateString("en-US", { weekday: "long", month: "long", day: "numeric", year: "numeric" });
  const time = at.toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" });
  return `${day}, ${time}${zone ? `, ${zone}` : ""}`;
}

const pair = (big: string, small: number, unit: string) => (small ? `${big} ${small} ${unit}` : big);

/** "380 ms", "8.4 s", "3 min 20 s", "2 h 5 min", "3 days 2 h". */
export function sayDuration(ms: number): string {
  if (ms < 999.5) return `${Math.round(ms)} ms`;
  if (ms < 9_950) return `${Number((ms / 1000).toFixed(1))} s`;
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s} s`;
  if (s < 3600) return pair(`${Math.floor(s / 60)} min`, s % 60, "s");
  if (s < 86_400) return pair(`${Math.floor(s / 3600)} h`, Math.floor((s % 3600) / 60), "min");
  return pair(plural(Math.floor(s / 86_400), "day"), Math.floor((s % 86_400) / 3600), "h");
}

/** Whole up to a million, then "14.8 million". */
export function sayCount(n: number): string {
  if (n < 1e6) return n.toLocaleString("en-US");
  const [by, unit] = n < 999.95e6 ? [1e6, "million"] : [1e9, "billion"];
  return `${Number((n / by).toFixed(1)).toLocaleString("en-US")} ${unit}`;
}

/** Every digit: an amount, a measure. */
export const sayNumber = (n: number): string => n.toLocaleString("en-US");

/** An identifier by its two ends, which is how it is compared by eye. */
export const shortId = (id: string): string => (id.length > 17 ? `${id.slice(0, 8)}…${id.slice(-4)}` : id);
