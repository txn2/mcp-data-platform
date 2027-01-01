import type { ProjectDate } from "@/api/portal/hooks/projectDates";
import { plural } from "@/lib/values";
import { sayDay, today } from "../work/workWords";

// The dates of a project in words (#3592).

export const NAME_MAX = 120;
export const NOTE_MAX = 500;

/** How many days one day is after another. */
export const daysTo = (day: string, from: string) => Math.round((Date.parse(day) - Date.parse(from)) / 86_400_000);

/** "Dec 24 to Jan 3, 2027", "Jan 18, 2027" */
export const sayDates = ({ first, last }: Pick<ProjectDate, "first" | "last">) => (last ? `${sayDay(first)} to ${sayDay(last)}` : sayDay(first));

/** "in 15 days", "today", "now, 3 days left", "4 days ago" */
export function sayFar({ first, last = first }: Pick<ProjectDate, "first" | "last">, now = today()): string {
  const [from, to] = [daysTo(first, now), daysTo(last, now)];
  if (from > 0) return from === 1 ? "tomorrow" : `in ${plural(from, "day")}`;
  if (to > 0) return `now, ${plural(to, "day")} left`;
  if (to === 0) return last === first ? "today" : "ends today";
  return to === -1 ? "yesterday" : `${plural(-to, "day")} ago`;
}

export const isPast = ({ first, last = first }: Pick<ProjectDate, "first" | "last">, now = today()) => last < now;
