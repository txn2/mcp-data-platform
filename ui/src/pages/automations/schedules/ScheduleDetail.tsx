import type { TimelineRow } from "@/api/automations/schedules";
import type { Schedule } from "@/api/automations/types";
import { Button } from "@/components/ui/button";
import { ScheduleLine } from "@/components/ui/schedule-line";
import { Status } from "@/components/ui/status";
import { dayNumber } from "@/lib/scheduleCron";
import type { TimelineSpan } from "@/lib/scheduleTimeline";
import { dayText, timeOf, type Here } from "@/lib/scheduleWords";
import { plural } from "@/lib/values";
import { toAutomation, toRun, type Base } from "../routes";
import type { Navigate } from "../words";
import { inText } from "../words";
import { MARK, sayCounts, sayOdd } from "./spans";
import { statusOf } from "./scheduleText";

export interface ScheduleDoing {
  /** The reader's persona lets them change a schedule, and not only pause it. */
  writes: boolean;
  base: Base;
  nameOf: (email: string) => string;
  go: Navigate;
  change: (s: Schedule) => void;
  turn: (s: Schedule, on: boolean) => void;
}

const LISTED = 30;
/** One that ended, or cannot start, is changed and not switched. */
export const canSwitch = (s: Schedule) => ["on", "running", "paused"].includes(s.state);

/** When it runs and how it stands. */
export function ScheduleStands({ schedule: s, here, nameOf }: { schedule: Schedule; here: Here; nameOf: (email: string) => string }) {
  return (
    <>
      <ScheduleLine cron={s.cron_spec} zone={s.timezone} status={statusOf(s, nameOf)} next={s.next_run_at ? new Date(s.next_run_at).getTime() : undefined} here={here} lastDay />
      {s.state === "cannot_run" && <Status word="Cannot start" tone="bad" why={s.reason} className="text-xs" />}
    </>
  );
}

function Runs({ row, span, here, doing }: { row: TimelineRow; span: TimelineSpan; here: Here; doing: ScheduleDoing }) {
  const more = row.marks.length - LISTED;
  const { id } = row.schedule.automation;
  const say = (at: number) => `${span.days > 1 ? `${dayText(dayNumber(at, here.zone), here)}, ` : ""}${timeOf(at, here.zone)}`;
  return (
    <>
      <ul>
        {row.marks.slice(0, LISTED).map((m) => {
          const at = new Date(m.at).getTime();
          return (
            <li key={m.at} className="flex flex-wrap items-baseline justify-between gap-x-3 border-t py-1.5">
              {m.run_id ? <Button type="button" variant="link" className="px-0 py-0 md:h-auto" onClick={() => doing.go(toRun(id, m.run_id!, doing.base))}>{say(at)}</Button> : <span>{say(at)}</span>}
              <Status word={MARK[m.what].word} tone={MARK[m.what].tone} />
            </li>
          );
        })}
      </ul>
      {more > 0 && <p className="text-xs text-muted-foreground">{plural(more, "more run")} later.</p>}
    </>
  );
}

/** What can be done with a schedule, or who can. */
export function ScheduleButtons({ schedule: s, doing }: { schedule: Schedule; doing: ScheduleDoing }) {
  return (
    <>
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={() => doing.go(toAutomation(s.automation.id, undefined, doing.base))}>Open the automation</Button>
        {s.can_change && doing.writes && <Button type="button" variant="outline" onClick={() => doing.change(s)}>Change the schedule…</Button>}
        {s.can_change && canSwitch(s) && <Button type="button" variant="outline" onClick={() => doing.turn(s, s.state === "paused")}>{s.state === "paused" ? "Resume" : "Pause"}</Button>}
      </div>
      {!s.can_change && <p className="text-xs text-muted-foreground">Only the owner{s.automation.owner && `, ${inText(doing.nameOf(s.automation.owner))},`} or an administrator can change this schedule.</p>}
    </>
  );
}

/** What one row of the timeline holds, once it is opened. */
export function ScheduleDetail({ row, span, caption, here, doing }: { row: TimelineRow; span: TimelineSpan; caption: string; here: Here; doing: ScheduleDoing }) {
  const odd = row.band ? sayOdd(row, span, here) : "";
  return (
    <div className="grid max-w-130 grid-cols-[minmax(0,1fr)] gap-2">
      <ScheduleStands schedule={row.schedule} here={here} nameOf={doing.nameOf} />
      <p className="text-xs text-muted-foreground">{caption}: {sayCounts(row.counts) || "no run"}.</p>
      {row.band ? odd && <p className="text-xs text-muted-foreground">{odd}</p> : <Runs row={row} span={span} here={here} doing={doing} />}
      <ScheduleButtons schedule={row.schedule} doing={doing} />
    </div>
  );
}
