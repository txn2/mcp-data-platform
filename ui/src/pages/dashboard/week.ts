import type { Rhythm } from "@/api/admin/hooks/dashboard";

const HOURS = 168;

/** The hours of the last 7 days as the week chart takes them: Monday first, the reader's clock. An hour still to come is left open. */
export function byWeek(hours: Rhythm["hours"] = []): (number | undefined)[] {
  const week = Array<number | undefined>(HOURS).fill(undefined);
  for (const { at, count } of hours) {
    const d = new Date(at);
    const i = ((d.getDay() + 6) % 7) * 24 + d.getHours();
    week[i] = (week[i] ?? 0) + count;
  }
  return week;
}
