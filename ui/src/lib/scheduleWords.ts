// A schedule in words, the same words everywhere (#3288).
import {
  clockChanges, DAY, DAY_NAMES, dayNumber, isEvery, momentsOf, MONTH_NAMES, runsOnDay,
  type Cron, type CronPart, type CronTimes,
} from "./scheduleCron";
import { zoneName } from "./fieldTime";
import { wallClock } from "./zonedTime";

/** The reader's own clock: the moment it is, and the zone they are in. */
export interface Here {
  now: number;
  zone: string;
}

export const listed = (items: string[]): string =>
  items.length < 2 ? items.join("") : `${items.slice(0, -1).join(", ")} and ${items[items.length - 1]}`;

export const capital = (text: string): string => text.charAt(0).toUpperCase() + text.slice(1);
const small = (text: string): string => text.charAt(0).toLowerCase() + text.slice(1);
const two = (n: number) => String(n).padStart(2, "0");

export function ordinal(n: number): string {
  if (n % 100 > 10 && n % 100 < 14) return `${n}th`;
  return `${n}${["th", "st", "nd", "rd"][n % 10] ?? "th"}`;
}

/** The city a zone is named after, by its name of today. */
export const cityOf = (zone: string): string => zoneName(zone).replace("Calcutta", "Kolkata");
export const clockOf = (zone: string): string => (zone === "UTC" ? "UTC" : `${cityOf(zone)} time`);

export const timeText = (hour: number, minute: number): string =>
  `${hour % 12 || 12}:${two(minute)} ${hour < 12 ? "AM" : "PM"}`;

// ---- moments ----

export function timeOf(at: number, zone: string): string {
  const w = wallClock(new Date(at), zone);
  return timeText(w.hour, w.minute);
}

/** "Wednesday, Dec 23", with the year when it is not this one. */
export function dayText(day: number, here: Here): string {
  const d = new Date(day * DAY);
  const year = d.getUTCFullYear();
  const thisYear = new Date(dayNumber(here.now, here.zone) * DAY).getUTCFullYear();
  return `${DAY_NAMES[d.getUTCDay()]}, ${MONTH_NAMES[d.getUTCMonth()]!.slice(0, 3)} ${d.getUTCDate()}${year === thisYear ? "" : `, ${year}`}`;
}

/** "today", "tomorrow" or "yesterday", when it is that day for the reader too. */
export function nearDay(at: number, zone: string, here: Here): string {
  const day = dayNumber(at, zone);
  if (day !== dayNumber(at, here.zone)) return "";
  return ["yesterday", "today", "tomorrow"][day - dayNumber(here.now, zone) + 1] ?? "";
}

/** "tomorrow, Wednesday, Dec 23, 8:00 AM" */
export function momentText(at: number, zone: string, here: Here): string {
  const near = nearDay(at, zone, here);
  return `${near ? `${near}, ` : ""}${dayText(dayNumber(at, zone), here)}, ${timeOf(at, zone)}`;
}

/** What a moment in another zone is for the reader, or "" when it is the same. */
export function forReader(at: number, zone: string, here: Here): string {
  if (zone === here.zone) return "";
  const time = timeOf(at, here.zone);
  if (time === timeOf(at, zone)) return "";
  const day = dayNumber(at, here.zone);
  const other = day === dayNumber(at, zone) ? "" : `${DAY_NAMES[new Date(day * DAY).getUTCDay()]}, `;
  return `${other}${time} for you`;
}

// ---- the sentence ----

const isRun = (values: number[]) => values.every((v, i) => !i || v === values[i - 1]! + 1);

function everyMinutes(minute: CronPart): string {
  if (minute.values.length === 60) return "Every minute";
  return minute.step > 1 && 60 % minute.step === 0 ? `Every ${minute.step} minutes` : "";
}

/** The part of the day in which it runs again and again. */
function during({ minute, hour }: CronTimes): string {
  const hours = hour.values;
  if (hours.length === 24) return "";
  if (isRun(hours)) return `from ${timeText(hours[0]!, 0)} to ${timeText(hours[hours.length - 1]!, minute.values[minute.values.length - 1]!)}`;
  const more = hours.length > 6 ? [`${hours.length - 6} more`] : [];
  return `in the hours of ${listed([...hours.slice(0, 6).map((h) => timeText(h, 0)), ...more])}`;
}

function minutesPast(values: number[]): string {
  if (values.length === 1 && values[0] === 0) return "on the hour";
  return `at ${values.length > 4 ? `${values.length} different minutes` : listed(values.map((m) => `:${two(m)}`))}`;
}

function atTimes({ minute, hour }: CronTimes): string {
  const times = hour.values.flatMap((h) => minute.values.map((m) => timeText(h, m)));
  if (times.length <= 6) return `at ${listed(times)}`;
  return `${times.length} times a day, first at ${times[0]}, last at ${times[times.length - 1]}`;
}

/** What repeats through the day, if anything does, and at which times. */
function timesOf(cron: CronTimes): { lead: string; times: string } {
  const { minute, hour } = cron;
  const often = everyMinutes(minute);
  if (often) return { lead: often, times: during(cron) };
  if (hour.values.length === 24) return { lead: "Every hour", times: minutesPast(minute.values) };
  if (hour.step > 1 && 24 % hour.step === 0 && minute.values.length === 1) {
    return { lead: `Every ${hour.step} hours`, times: `from ${timeText(0, minute.values[0]!)}` };
  }
  return { lead: "", times: atTimes(cron) };
}

function weekdays(values: number[]): string {
  const key = values.join();
  if (values.length === 7) return "Every day";
  if (key === "1,2,3,4,5") return "Weekdays";
  if (key === "0,6") return "Saturdays and Sundays";
  if (values.length > 3 && isRun(values)) return `${DAY_NAMES[values[0]!]}s to ${DAY_NAMES[values[values.length - 1]!]}s`;
  return listed(values.map((d) => `${DAY_NAMES[d]}s`));
}

function datesOf(day: CronPart): string {
  if (day.last) return "the last day";
  const more = day.values.length > 8 ? [`${day.values.length - 8} more days`] : [];
  return `the ${listed([...day.values.slice(0, 8).map(ordinal), ...more])}`;
}

/** Which days, and the months when the days do not name them already. */
function daysOf({ day, month, weekday }: CronTimes): { days: string; months: string } {
  const months = month.values.length === 12 ? "" : listed(month.values.map((m) => MONTH_NAMES[m - 1]!));
  if (day.star) return { days: weekdays(weekday.values), months: months && ` in ${months}` };
  const dates = `On ${datesOf(day)} of ${months || "each month"}`;
  if (!weekday.star) return { days: `${dates}, and also on every ${listed(weekday.values.map((d) => DAY_NAMES[d]!))}`, months: "" };
  if (month.values.length !== 1) return { days: dates, months: "" };
  return { days: day.last ? `On the last day of ${months}` : `On ${months} ${listed(day.values.map(String))}`, months: "" };
}

function everyText(minutes: number): string {
  if (minutes % 1) return `Every ${Math.round(minutes * 60)} seconds`;
  if (minutes % 60 === 0) return minutes === 60 ? "Every hour" : `Every ${minutes / 60} hours`;
  return minutes === 1 ? "Every minute" : `Every ${minutes} minutes`;
}

/** Days after a rhythm: "Every 15 minutes, on weekdays". */
function afterLead(days: string, months: string): string {
  if (days === "Every day") return months ? `, every day${months}` : "";
  if (days === "Weekdays") return `, on weekdays${months}`;
  return DAY_NAMES.some((d) => days.startsWith(d)) ? `, on ${days}${months}` : `, ${small(days)}${months}`;
}

/** "Weekdays at 8:00 AM" */
export function cronWords(cron: Cron): string {
  if (isEvery(cron)) return `${everyText(cron.every)}, starting when it was saved`;
  const { lead, times } = timesOf(cron);
  const { days, months } = daysOf(cron);
  if (!lead) return `${days}${months} ${times}`;
  return `${lead}${times && ` ${times}`}${afterLead(days, months)}`;
}

/** "Weekdays at 8:00 AM, Los Angeles time" */
export const cronSentence = (cron: Cron, zone: string): string =>
  isEvery(cron) ? cronWords(cron) : `${cronWords(cron)}, ${clockOf(zone)}`;

/** What the nights when the clocks change do to it, in the next year. */
export function clockNotes(cron: Cron, zone: string, here: Here): string[] {
  if (isEvery(cron) || cron.minute.values.length * cron.hour.values.length > 12) return [];
  const times = cron.hour.values.flatMap((h) => cron.minute.values.map((m) => ({ h, m })));
  return clockChanges(zone, dayNumber(here.now, zone), 366)
    .filter((change) => runsOnDay(cron, change.day))
    .flatMap(({ day }) => times.flatMap(({ h, m }) => {
      const shown = momentsOf(day * DAY + h * 3_600_000 + m * 60_000, zone).length;
      const night = `On ${dayText(day, here)}, the clocks go`;
      if (shown === 0) return [`${night} forward and skip ${timeText(h, m)}. The automation does not run at that time.`];
      return shown === 2 ? [`${night} back and ${timeText(h, m)} occurs twice. The automation runs both times.`] : [];
    }));
}
