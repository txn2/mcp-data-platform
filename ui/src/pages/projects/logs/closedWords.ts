import type { ReportClosed } from "@/api/portal/hooks/logReport";
import type { ClosedDays } from "@/api/portal/hooks/logs";
import { nameOf } from "@/components/logs/logWords";
import { sayDate } from "@/lib/values";

/** "November 30", with the year where it is another one. */
export const dayName = (day: string) => sayDate(new Date(`${day}T12:00:00`));

/** "Closed up to November 30 by Marcus Johnson" (#3737). */
export const sayClosedDays = ({ up_to, by }: ClosedDays) => `Closed up to ${dayName(up_to)} by ${nameOf(by)}`;

/** What a report says of the days it shows, "" where none of them is closed (#3737). */
export function sayClosedReport(closed?: ReportClosed): string {
  if (closed?.period === "whole") return "All days of this report are closed. Its entries can no longer change.";
  if (closed?.period !== "part") return "";
  return closed.up_to ? `Closed up to ${dayName(closed.up_to)}. Entries of later days can still change.` : "Some days of this report are closed, and others are still open.";
}
