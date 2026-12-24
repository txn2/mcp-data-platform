import * as React from "react";
import { Clock, TriangleAlert, type LucideIcon } from "lucide-react";

import { dayNumber, isEvery, nextRuns, readCron, runsOnDay, type Cron, type CronOptions, type Run } from "@/lib/scheduleCron";
import { capital, clockNotes, cronSentence, dayText, forReader, nearDay, timeOf, type Here } from "@/lib/scheduleWords";

function Warning({ icon: Icon, children }: { icon: LucideIcon; children: React.ReactNode }) {
  return (
    <p className="flex gap-1.5 text-xs text-warn">
      <Icon className="mt-0.5 size-3.5 shrink-0" aria-hidden />
      <span className="min-w-0">{children}</span>
    </p>
  );
}

function NextRun({ run, zone, here }: { run: Run; zone: string; here: Here }) {
  const near = nearDay(run.at, zone, here);
  const mine = forReader(run.at, zone, here);
  return (
    <li className="flex flex-wrap justify-between gap-x-3 gap-y-0.5 border-t py-1.5">
      <span>
        {near && <><b>{capital(near)}</b>, </>}
        {dayText(dayNumber(run.at, zone), here)}
      </span>
      <span className="ml-auto text-right">
        {timeOf(run.at, zone)}
        {run.turn && <span className="text-muted-foreground"> ({run.turn === 1 ? "first" : "second"} time)</span>}
        {mine && <span className="block text-xs text-muted-foreground">{mine}</span>}
      </span>
    </li>
  );
}

/** "2027-06-30" as a day counted from 1970. */
const dayOf = (date: string) => Date.parse(`${date}T00:00Z`) / 86_400_000;

function EndNote({ ends, any }: { ends: string; any: boolean }) {
  const day = new Date(`${ends}T12:00Z`).toLocaleString("en-US", { timeZone: "UTC", month: "short", day: "numeric", year: "numeric" });
  return <p className="text-xs text-muted-foreground">{any ? `It stops after ${day}.` : "It never runs, because the last day comes first."}</p>;
}

/** Said when today is one of its days and the time is already past. */
function startNote(cron: Cron, zone: string, here: Here, first?: Run): string {
  const today = dayNumber(here.now, zone);
  if (isEvery(cron) || !first || !runsOnDay(cron, today) || dayNumber(first.at, zone) === today) return "";
  return `Today’s time has passed, so it starts ${nearDay(first.at, zone, here) || `on ${dayText(dayNumber(first.at, zone), here)}`}.`;
}

const eitherDay = (cron: Cron) => !isEvery(cron) && !cron.day.star && !cron.weekday.star;

function Runs({ cron, zone, here, ends }: { cron: Cron; zone: string; here: Here; ends?: string }) {
  const runs = React.useMemo(() => {
    const all = nextRuns(cron, zone, here.now, 5);
    return ends ? all.filter((r) => dayNumber(r.at, zone) <= dayOf(ends)) : all;
  }, [cron, zone, here.now, ends]);
  const notes = React.useMemo(() => clockNotes(cron, zone, here).slice(0, 2), [cron, zone, here]);
  const start = startNote(cron, zone, here, runs[0]);
  return (
    <>
      <p role="status" className="font-semibold">{cronSentence(cron, zone)}.</p>
      {runs.length > 0 && <ol>{runs.map((r) => <NextRun key={r.at} run={r} zone={zone} here={here} />)}</ol>}
      {ends && <EndNote ends={ends} any={runs.length > 0} />}
      {start && <p className="text-xs text-muted-foreground">{start}</p>}
      {eitherDay(cron) && <Warning icon={TriangleAlert}>A day of the month and a day of the week: it runs when either one fits.</Warning>}
      {notes.map((n) => <Warning key={n} icon={Clock}>{n}</Warning>)}
    </>
  );
}

export interface ScheduleAnswerProps extends CronOptions {
  cron: string;
  zone: string;
  here: Here;
  /** The last day it runs, such as 2027-06-30. */
  ends?: string;
  /** What it belongs to is turned off, so it runs only when that is on again. */
  off?: boolean;
  /** What is wrong with the choice, shown in place of the runs. */
  problem?: string;
  /** Shows the expression as well, for a choice that was not typed as one. */
  showCron?: boolean;
}

/** What a schedule will do: its sentence, the next five runs and what is
 * unusual about them. */
export function ScheduleAnswer({ cron, zone, here, ends, off, problem, showCron, lastDay }: ScheduleAnswerProps) {
  const read = React.useMemo(() => readCron(cron, { lastDay }), [cron, lastDay]);
  const wrong = problem || ("error" in read ? read.error : "") || (zone ? "" : "Choose a time zone first.");
  return (
    <div role="group" aria-label="When it will run" className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2 rounded-lg border bg-background p-3 break-words">
      <h4 className="text-xs font-semibold text-soft-foreground">When it will run{!wrong && off && " when the automation is on again"}</h4>
      {wrong || "error" in read ? (
        <p className="text-muted-foreground">{wrong}</p>
      ) : (
        <>
          <Runs cron={read} zone={zone} here={here} ends={ends} />
          {showCron && <p className="text-xs text-muted-foreground">As a cron expression: <code className="font-mono text-code">{cron}</code></p>}
        </>
      )}
    </div>
  );
}
