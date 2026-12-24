import * as React from "react";

import { DAY, DAY_NAMES, dayNumber, readCron } from "@/lib/scheduleCron";
import { countText, RUN_WORDS, startCounts, troubleText, type Lane, type RunState, type TimelineRun, type TimelineSpan } from "@/lib/scheduleTimeline";
import { clockOf, cronWords, dayText, timeOf, timeText, type Here } from "@/lib/scheduleWords";
import { cn } from "@/lib/utils";
import { ScheduleLine, type ScheduleStatus } from "./schedule-line";
import { Status } from "./status";

export interface TimelineSchedule {
  id: string;
  /** What it starts. */
  name: string;
  cron: string;
  zone: string;
  status?: ScheduleStatus;
  /** The runs of the range on screen: what ran, and what is planned. */
  runs: TimelineRun[];
}

export interface LanesProps {
  lanes: Lane<TimelineSchedule>[];
  span: TimelineSpan;
  /** What the span is called, such as "Today, Tuesday, Dec 22". */
  title: string;
  here: Here;
  place: (at: number) => number;
}

export const wordsOf = (cron: string): string => {
  const read = readCron(cron, { lastDay: true });
  return "error" in read ? cron : cronWords(read);
};

const TRACK = "relative block h-6 bg-[linear-gradient(var(--color-border),var(--color-border))] bg-[length:100%_1px] bg-[position:0_50%] bg-no-repeat";
const COLUMNS = "grid grid-cols-[minmax(0,1fr)] gap-1 md:grid-cols-[230px_minmax(0,1fr)] md:items-center md:gap-3";
const MARKS: Record<RunState, string> = {
  done: "bg-ok",
  failed: "top-0 h-6 bg-destructive",
  missed: "border-2 border-warn bg-card",
  running: "bg-primary",
  late: "bg-warn",
  planned: "border-2 border-primary bg-card",
  off: "border border-dashed border-muted-foreground bg-card",
};

function Mark({ state, left, title }: { state: RunState; left: string; title?: string }) {
  return <i aria-hidden className={cn("absolute top-1 -ml-0.75 h-4 w-1.5 rounded-[2px]", MARKS[state])} style={{ left }} title={title} />;
}

const percent = (n: number) => `${(n * 100).toFixed(2)}%`;

function Marks({ lane, here, place }: { lane: Lane<TimelineSchedule>; here: Here; place: (at: number) => number }) {
  const shown = lane.allDay ? lane.runs.filter((r) => r.state === "failed" || r.state === "missed").slice(0, 60) : lane.runs;
  return (
    <>
      {lane.allDay && <i aria-hidden className={cn("absolute inset-x-0 top-2 h-2 rounded-[2px]", lane.schedule.status?.kind === "paused" ? "border border-dashed border-muted-foreground" : "bg-primary/35")} />}
      {shown.map((r) => <Mark key={r.at} state={r.state} left={percent(place(r.at))} title={`${timeOf(r.at, here.zone)}: ${RUN_WORDS[r.state].word}`} />)}
    </>
  );
}

const LISTED = 30;

/** What a row holds, once it is opened. */
function Detail({ lane, span, title, here, actions }: Omit<LanesProps, "lanes" | "place"> & { lane: Lane<TimelineSchedule>; actions: React.ReactNode }) {
  const { schedule, runs } = lane;
  const trouble = troubleText(runs, span, here);
  return (
    <div className="grid max-w-130 grid-cols-[minmax(0,1fr)] gap-2 pt-2 pb-3.5">
      <ScheduleLine cron={schedule.cron} zone={schedule.zone} status={schedule.status} here={here} lastDay />
      <p className="text-xs text-muted-foreground">{title}: {countText(runs)}.</p>
      {lane.allDay ? trouble && <p className="text-xs text-muted-foreground">{trouble}</p> : (
        <ul>
          {runs.slice(0, LISTED).map((r) => (
            <li key={r.at} className="flex flex-wrap justify-between gap-x-3 border-t py-1.5">
              <span>{span.days > 1 && `${dayText(dayNumber(r.at, here.zone), here)}, `}{timeOf(r.at, here.zone)}</span>
              <Status word={RUN_WORDS[r.state].word} tone={RUN_WORDS[r.state].tone} />
            </li>
          ))}
        </ul>
      )}
      <div className="flex flex-wrap gap-2">{actions}</div>
    </div>
  );
}

function Row({ open, onOpen, now, ...detail }: Omit<LanesProps, "lanes"> & { lane: Lane<TimelineSchedule>; open: boolean; onOpen: () => void; now: string | null; actions: React.ReactNode }) {
  const { lane, here, place } = detail;
  const { schedule } = lane;
  return (
    <li className="border-t">
      <button type="button" data-focus={`row-${schedule.id}`} aria-expanded={open} className={cn(COLUMNS, "min-h-11 w-full cursor-pointer py-1.5 text-left outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring")} onClick={onOpen}>
        <span className="grid min-w-0">
          <b className={cn("line-clamp-2 font-medium break-words", schedule.status?.kind === "paused" && "text-muted-foreground")}>{schedule.name}</b>
          <span className="text-xs text-muted-foreground">{wordsOf(schedule.cron)}{schedule.zone !== here.zone && !lane.allDay && `, ${clockOf(schedule.zone)}`}</span>
        </span>
        <span className={TRACK}>
          <span className="sr-only">{countText(lane.runs)}</span>
          {now && <i aria-hidden className="absolute -top-1.5 h-9 border-l border-soft-foreground" style={{ left: now }} />}
          <Marks lane={lane} here={here} place={place} />
        </span>
      </button>
      {open && <Detail {...detail} />}
    </li>
  );
}

function Axis({ span }: { span: TimelineSpan }) {
  const ticks = span.days > 1
    ? Array.from({ length: 7 }, (_, i) => {
      const day = new Date((span.first + i) * DAY);
      return { at: i / 7, text: `${DAY_NAMES[day.getUTCDay()]!.slice(0, 3)} ${day.getUTCDate()}`, phone: true };
    })
    : [0, 3, 6, 9, 12, 15, 18, 21].map((h) => ({ at: h / 24, text: timeText(h, 0).replace(":00", ""), phone: h % 6 === 0 }));
  return (
    <div aria-hidden className="relative h-5 text-xs text-muted-foreground">
      {ticks.map((t) => <span key={t.text} className={cn("absolute whitespace-nowrap", !t.phone && "max-md:hidden", span.days > 1 && "max-md:w-[14%] max-md:whitespace-normal")} style={{ left: percent(t.at) }}>{t.text}</span>)}
    </div>
  );
}

/** How many start in each stretch, so a crowded hour is seen before any row. */
function Starts({ lanes, span, place }: Pick<LanesProps, "lanes" | "span" | "place">) {
  const counts = startCounts(lanes, span, place);
  const most = Math.max(...counts);
  const stretch = span.days > 1 ? "6 hours" : "hour";
  return (
    <div className={COLUMNS}>
      <span className="text-xs text-muted-foreground">
        Starts {span.days > 1 ? "every 6 hours" : "each hour"}{most > 0 && `, ${most} at most`}{lanes.some((l) => l.allDay) && ", without those that run all day"}
      </span>
      <div role="img" aria-label={`Most in one ${stretch}: ${most}`} className="flex h-9 items-end gap-px border-b">
        {counts.map((n, i) => <span key={i} title={String(n)} className="min-w-0 flex-1 rounded-t-[1px] bg-muted-foreground" style={{ height: percent(n / Math.max(1, most)) }} />)}
      </div>
    </div>
  );
}

const KEY: [RunState, string][] = [
  ["done", "Done"], ["failed", "Failed"], ["missed", "Did not run"], ["running", "Running"],
  ["late", "Has not started yet"], ["planned", "Planned"], ["off", "Paused"],
];

/** What the marks on screen mean. */
export function ScheduleKey({ lanes }: { lanes: Lane<TimelineSchedule>[] }) {
  const used = new Set(lanes.flatMap((l) => l.runs.map((r) => r.state)));
  if (!used.size) return null;
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
      {KEY.filter(([state]) => used.has(state)).map(([state, text]) => (
        <span key={state} className="inline-flex items-center gap-1.5"><span className="relative h-6 w-2"><Mark state={state} left="3px" /></span>{text}</span>
      ))}
    </div>
  );
}

/** One row for each schedule, on one axis. A row opens to its runs in words. */
export function ScheduleDrawing({ all, lanes, limit, actions, ...rest }: LanesProps & {
  /** Every lane of the span, also those a filter leaves out: the bars count them all. */
  all: Lane<TimelineSchedule>[];
  limit: number;
  actions: (schedule: TimelineSchedule) => React.ReactNode;
}) {
  const { span, here, place } = rest;
  const [open, setOpen] = React.useState("");
  const now = here.now >= span.from && here.now < span.to ? percent(place(here.now)) : null;
  return (
    <>
      <Starts lanes={all} span={span} place={place} />
      <div className={COLUMNS}><span className="max-md:hidden" /><Axis span={span} /></div>
      <ul>
        {lanes.slice(0, limit).map((lane) => {
          const { id } = lane.schedule;
          return <Row key={id} {...rest} lane={lane} now={now} open={open === id} onOpen={() => setOpen(open === id ? "" : id)} actions={actions(lane.schedule)} />;
        })}
      </ul>
    </>
  );
}
