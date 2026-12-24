import * as React from "react";
import { CalendarClock, CirclePause, CircleX, Clock, LoaderCircle, TriangleAlert, type LucideIcon } from "lucide-react";

import { dayNumber, nextRuns, readCron, type CronOptions } from "@/lib/scheduleCron";
import { useHere } from "@/lib/scheduleHere";
import { cronSentence, forReader, momentText, timeOf, type Here } from "@/lib/scheduleWords";
import { cn } from "@/lib/utils";

/** How a saved schedule stands. Without one, it is waiting for its next run. */
export type ScheduleStatus =
  | { kind: "running"; since: number }
  | { kind: "late"; due: number }
  | { kind: "paused"; by?: string }
  /** What it belongs to is turned off. */
  | { kind: "stopped" }
  /** The server cannot read it. `why` completes "It cannot be read: …". */
  | { kind: "unreadable"; why: string };

interface Shown {
  icon: LucideIcon;
  tone?: string;
  spin?: boolean;
  text: React.ReactNode;
}

/** The time alone today, with its day otherwise. */
const when = (at: number, here: Here) => (dayNumber(at, here.zone) === dayNumber(here.now, here.zone) ? timeOf(at, here.zone) : momentText(at, here.zone, here));

function standing(status: ScheduleStatus, here: Here): Shown {
  switch (status.kind) {
    case "running":
      return { icon: LoaderCircle, spin: true, text: `Running now, since ${when(status.since, here)}` };
    case "late":
      return { icon: Clock, tone: "text-warn", text: `Was due at ${when(status.due, here)}. It has not started yet.` };
    case "paused":
      return { icon: CirclePause, text: `Paused${status.by ? ` by ${status.by}` : ""}. It does not run.` };
    case "stopped":
      return { icon: CirclePause, text: "It does not run while the automation is off." };
    case "unreadable":
      return { icon: CircleX, tone: "text-destructive", text: `It cannot be read: ${status.why}` };
  }
}

/** The reason follows a colon, so it starts small. */
const unreadable = (error: string): ScheduleStatus => ({ kind: "unreadable", why: error.charAt(0).toLowerCase() + error.slice(1) });

function waiting(at: number | undefined, zone: string, here: Here): Shown {
  if (at === undefined) return { icon: TriangleAlert, tone: "text-warn", text: "It never runs. No year has this day." };
  const mine = forReader(at, zone, here);
  return { icon: CalendarClock, text: <>Next: {momentText(at, zone, here)}{mine && <span className="text-muted-foreground">. {mine}</span>}</> };
}

function State({ icon: Icon, tone, spin, text }: Shown) {
  return (
    <span className={cn("flex items-start gap-1.5 text-xs text-soft-foreground", tone)}>
      <Icon className={cn("mt-0.5 size-3.5 shrink-0", spin && "motion-safe:animate-spin")} aria-hidden />
      <span className="min-w-0">{text}</span>
    </span>
  );
}

export interface ScheduleLineProps extends CronOptions {
  /** The expression, or "" for what is not on a schedule. */
  cron: string;
  zone: string;
  status?: ScheduleStatus;
  /** The next run as the server has it. Worked out here when it is left out. */
  next?: number;
  here?: Here;
  className?: string;
}

/** A schedule wherever it is only mentioned: what it is, and how it stands. */
export function ScheduleLine({ cron, zone, status, next, here: given, lastDay, className }: ScheduleLineProps) {
  const here = useHere(given);
  if (!cron) return <div className={className}>Not on a schedule</div>;
  const read = readCron(cron, { lastDay });
  const broken = "error" in read;
  const stands = broken && status?.kind !== "unreadable" ? unreadable(read.error) : status;
  const words = broken || stands?.kind === "unreadable" ? <code className="font-mono text-code">{cron}</code> : cronSentence(read, zone);
  const due = () => next ?? (broken ? undefined : nextRuns(read, zone, here.now, 1)[0]?.at);
  return (
    <div className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] gap-0.5 break-words", className)}>
      <div>{words}</div>
      <State {...(stands ? standing(stands, here) : waiting(due(), zone, here))} />
    </div>
  );
}
