import type { Schedule, ScheduleState } from "@/api/automations/types";
import type { ScheduleStatus } from "@/components/ui/schedule-line";
import { DAY, dayNumber } from "@/lib/scheduleCron";
import { capital, dayText, nearDay, timeOf, type Here } from "@/lib/scheduleWords";

// What the page says about a schedule, and how it stands.

export const STATE: Record<ScheduleState, string> = {
  on: "On",
  running: "Running now",
  overdue: "Overdue",
  paused: "Paused",
  ended: "Ended",
  off: "Automation is turned off",
  cannot_run: "Cannot start",
  unreadable: "Cannot be read",
};

export const HOW_OFTEN: Record<string, string> = {
  minutes: "Every few minutes",
  hours: "Every hour or so",
  days: "Daily",
  weeks: "Weekly",
  months: "Monthly or less often",
  unknown: "Cannot be read",
};

const ms = (at: string) => new Date(at).getTime();

/** "Tomorrow, 8:00 AM", "Tuesday, Dec 29, 8:00 AM". */
export const dayAndTime = (at: number, here: Here): string => `${capital(nearDay(at, here.zone, here) || dayText(dayNumber(at, here.zone), here))}, ${timeOf(at, here.zone)}`;

interface Next {
  text: string;
  tone?: "warn" | "bad" | "off";
}

const since = (word: string, at: string | undefined, else_: string, here: Here) => (at ? `${word} since ${timeOf(ms(at), here.zone)}` : else_);

const NEXT: Record<ScheduleState, (s: Schedule, here: Here) => Next> = {
  unreadable: () => ({ text: STATE.unreadable, tone: "bad" }),
  cannot_run: () => ({ text: STATE.cannot_run, tone: "bad" }),
  paused: () => ({ text: STATE.paused, tone: "off" }),
  off: () => ({ text: STATE.off, tone: "off" }),
  ended: () => ({ text: STATE.ended, tone: "off" }),
  overdue: (s, here) => ({ text: since("Overdue", s.next_run_at, STATE.overdue, here), tone: "warn" }),
  running: (s, here) => ({ text: since("Running", s.running_since, STATE.running, here) }),
  on: (s, here) => (s.next_run_at ? { text: dayAndTime(ms(s.next_run_at), here) } : { text: "Never: no year has this day", tone: "warn" }),
};

/** Its next run, or why there is none. */
export const sayNext = (s: Schedule, here: Here): Next => NEXT[s.state](s, here);

/** How it stands, for the shared line that says a schedule. */
export function statusOf(s: Schedule, nameOf: (email: string) => string): ScheduleStatus | undefined {
  switch (s.state) {
    case "running":
      return s.running_since ? { kind: "running", since: ms(s.running_since) } : undefined;
    case "overdue":
      return s.next_run_at ? { kind: "late", due: ms(s.next_run_at) } : undefined;
    case "paused":
      return { kind: "paused", by: s.changed_by && nameOf(s.changed_by).replace(/^You$/, "you") };
    case "off":
      return { kind: "stopped" };
    case "unreadable":
      return { kind: "unreadable", why: s.reason ?? "" };
    default:
      return undefined;
  }
}

/** A calendar day as the server writes it. */
export const dayId = (day: number) => new Date(day * DAY).toISOString().slice(0, 10);
export const dayOf = (id: string) => Math.round(Date.parse(id) / DAY);
