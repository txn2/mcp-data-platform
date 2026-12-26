import { plural } from "@/lib/values";

const MINUTE = 60_000;
const DAY = 1440;

/** The whole minutes that have gone by. */
export const minutesSince = (at: string) => Math.max(0, Math.floor((Date.now() - Date.parse(at)) / MINUTE));

/** "32 minutes", "5 hours", "3 days" */
export function sayLength(minutes: number): string {
  if (minutes < 60) return plural(minutes, "minute");
  return minutes < 2 * DAY ? plural(Math.floor(minutes / 60), "hour") : plural(Math.floor(minutes / DAY), "day");
}
