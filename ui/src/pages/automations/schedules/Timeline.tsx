import { useRef, useState } from "react";
import { CalendarX, ChevronLeft, ChevronRight, Clock, TriangleAlert, type LucideIcon } from "lucide-react";

import type { Span, TimelineMore, TimelineRow } from "@/api/automations/schedules";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { boxClass } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Say } from "@/components/ui/say";
import { useElementWidth } from "@/hooks/useElementWidth";
import { useIsMobile } from "@/hooks/useIsMobile";
import { zoneName } from "@/lib/fieldTime";
import { clockChanges, dayNumber } from "@/lib/scheduleCron";
import type { TimelineSpan } from "@/lib/scheduleTimeline";
import { dayText, listed, timeOf, type Here } from "@/lib/scheduleWords";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { inText, quoted, titleOf } from "../words";
import { BusyNote } from "./BusyNote";
import { Axis, DrawnRow, Grid, Key, Starts, trackOf } from "./Drawing";
import { InWords } from "./InWords";
import { PartHead, type Folds } from "./PartHead";
import type { ScheduleDoing } from "./ScheduleDetail";
import { dayId, dayOf } from "./scheduleText";
import { captionOf, FIRST_DAY, hasRuns, LAST_DAY, moved, PARTS, partsOf, spanOf, SPANS, startsOf, type Part } from "./spans";

const FIRST = 25;
const MORE = 50;

/** Which stretch of time is shown, kept in the address of the page. */
export interface Shown {
  by: Span;
  /** A day counted from 1970. */
  day: number;
  onShow: (change: { by?: Span; day?: string }) => void;
}

function Move({ dir, shown: { by, day, onShow } }: { dir: 1 | -1; shown: Shown }) {
  const to = moved(by, day, dir);
  const Icon = dir > 0 ? ChevronRight : ChevronLeft;
  const label = dir > 0 ? SPANS[by].on : SPANS[by].back;
  return <Button type="button" variant="ghost" size="icon" aria-label={label} title={label} disabled={!to} onClick={() => to && onShow({ day: to })}><Icon aria-hidden /></Button>;
}

function GoTo({ day, onShow }: Pick<Shown, "day" | "onShow">) {
  const take = (value: string) => value >= FIRST_DAY && value <= LAST_DAY && onShow({ day: value });
  return (
    <label className="flex items-center gap-2 text-xs text-muted-foreground">
      <span className="max-md:sr-only">Go to</span>
      <Input type="date" className={cn(boxClass, "h-control w-38 md:w-42")} min={FIRST_DAY} max={LAST_DAY} key={day} defaultValue={dayId(day)} onChange={(e) => take(e.target.value)} />
    </label>
  );
}

/** Moves through time: earlier, now, later, and how much is seen at once. */
export function TimeBar({ shown, span, here }: { shown: Shown; span: TimelineSpan; here: Here }) {
  const phone = useIsMobile();
  const holdsNow = here.now >= span.from && here.now < span.to;
  const today = <Button type="button" variant="outline" disabled={holdsNow} onClick={() => shown.onShow({ day: dayId(dayNumber(here.now, here.zone)) })}>Today</Button>;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <div className="flex min-w-0 items-center gap-2 max-md:w-full md:mr-auto">
        <Move dir={-1} shown={shown} />
        {!phone && today}
        {!phone && <Move dir={1} shown={shown} />}
        <h2 aria-live="polite" className="min-w-0 text-base font-semibold max-md:flex-1 max-md:text-center md:ml-1">{captionOf(span, here)}</h2>
        {phone && <Move dir={1} shown={shown} />}
      </div>
      <SegmentedControl label="Time range" value={shown.by} onChange={(by) => shown.onShow({ by })} options={(Object.keys(SPANS) as Span[]).map((v) => ({ value: v, label: SPANS[v].label, text: SPANS[v].label }))} />
      {phone && !holdsNow && today}
      <GoTo day={shown.day} onShow={shown.onShow} />
    </div>
  );
}

function Warns({ icon: Icon = TriangleAlert, children }: { icon?: LucideIcon; children: React.ReactNode }) {
  return <p className="flex items-start gap-1.5 text-warn"><Icon aria-hidden className="mt-1 size-3.5 shrink-0" /><span className="min-w-0">{children}</span></p>;
}

const HOUR = 3_600_000;

function ClockNote({ day, forward, here }: { day: string; forward: boolean; here: Here }) {
  const [change] = clockChanges(here.zone, dayOf(day), 1);
  const at = change ? change.wall : 2 * HOUR;
  const turn = `from ${timeOf(at, "UTC")} to ${timeOf(at + (forward ? HOUR : -HOUR), "UTC")}`;
  const night = `On ${dayText(dayOf(day), here)}, the clocks go`;
  return <Warns icon={Clock}>{forward
    ? `${night} forward ${turn}. A schedule between these times does not run on that day.`
    : `${night} back ${turn}. A schedule between these times runs twice on that day.`}</Warns>;
}

function Unreadable({ row: { schedule: s }, doing }: { row: TimelineRow; doing: ScheduleDoing }) {
  return (
    <Warns>
      The schedule of {quoted(titleOf(s.automation), 40)} cannot be read{s.reason ? `: ${s.reason.replace(/\.$/, "")}` : ""}. The automation does not run on this schedule.{" "}
      {s.can_change ? doing.writes && <Button type="button" variant="link" className="px-0" onClick={() => doing.change(s)}>Change the schedule…</Button> : `Only the owner, ${inText(doing.nameOf(s.automation.owner))}, or an administrator can change it.`}
    </Warns>
  );
}

/** The schedules without a run in this time, by name. */
function Without({ rows, by }: { rows: TimelineRow[]; by: Span }) {
  const none = rows.filter((r) => !hasRuns(r) && r.schedule.state !== "unreadable");
  if (none.length === 0) return null;
  const names = none.slice(0, 3).map((r) => quoted(titleOf(r.schedule.automation), 40));
  const more = none.length - names.length;
  return <p className="text-xs text-muted-foreground">{plural(none.length, "schedule")} {none.length === 1 ? "has" : "have"} no run {SPANS[by].within}: {listed([...names, ...(more > 0 ? [`${sayCount(more)} more`] : [])])}.</p>;
}

interface Props {
  rows: TimelineRow[];
  /** What the server said, with the time that the rows are of. */
  more: TimelineMore;
  here: Here;
  doing: ScheduleDoing;
  folds: Folds;
  /** Only what starts at the busiest minute is shown. */
  only: boolean;
  onOnly: (on: boolean) => void;
}

interface DrawnParts {
  parts: Part[];
  /** How many runs start in each part of the drawing. */
  starts: number[];
  by: Span;
  span: TimelineSpan;
  here: Here;
  doing: ScheduleDoing;
  folds: Folds;
  marked?: number;
}

/** A part has its own rows and its own way to show more, so that a long one does not hide the next. */
function PartRows({ part, by, span, here, doing, marked, width, folds }: Omit<DrawnParts, "parts" | "starts"> & { part: Part; width: number }) {
  const [open, setOpen] = useState<string | null>(null);
  const [limit, setLimit] = useState(FIRST);
  const more = part.rows.length - limit;
  return (
    <section aria-label={PARTS[part.id]}>
      <PartHead part={part} folds={folds} />
      {!folds.has(part.id) && (
        <>
          <div className="relative">
            <Grid by={by} span={span} here={here} marked={marked} />
            <ul>
              {part.rows.slice(0, limit).map((d) => {
                const { id } = d.row.schedule;
                return <DrawnRow key={id} drawn={d} width={width} span={span} here={here} open={open === id} onOpen={() => setOpen(open === id ? null : id)} caption={captionOf(span, here)} doing={doing} />;
              })}
            </ul>
          </div>
          {more > 0 && <Button type="button" variant="link" className="px-2" onClick={() => setLimit(limit + MORE)}>Show more schedules ({sayCount(more)} left)</Button>}
        </>
      )}
    </section>
  );
}

function OnTracks({ parts, starts, width, ...of }: DrawnParts & { width: number }) {
  const { by, span, here, marked, folds } = of;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      {/* The hours stay in view under the top of the page. */}
      <div className="sticky pinned-top z-3 border-b bg-card pt-2">
        <Starts starts={starts} by={by} span={span} here={here} marked={marked} />
        <Axis by={by} span={span} here={here} />
      </div>
      {parts.map((p) => <PartRows key={p.id} part={p} width={width} {...of} />)}
      <div className="pt-2"><Key rows={parts.filter((p) => !folds.has(p.id)).flatMap((p) => p.rows)} width={width} span={span} /></div>
    </div>
  );
}

/** When the automations run: past runs with how they went, and planned ones (#3400, #3646). */
export function Timeline({ rows, more, here, doing, folds, only, onOnly }: Props) {
  const phone = useIsMobile();
  const box = useRef<HTMLElement>(null);
  const width = trackOf(useElementWidth(box, 1100));
  const { busy } = more;
  const { by, span } = spanOf(more, here.zone);
  const narrowed = only && busy !== undefined;
  const parts = partsOf(narrowed ? rows.filter((r) => busy.schedules.includes(r.schedule.id)) : rows, span.from);
  const drawn: DrawnParts = {
    parts, by, span, here, doing, folds,
    starts: narrowed ? startsOf(parts.flatMap((p) => p.rows), span, by) : more.starts,
    marked: narrowed ? new Date(busy.at).getTime() : undefined,
  };
  return (
    <section ref={box} aria-label="Timeline" className="grid grid-cols-[minmax(0,1fr)] gap-3 rounded-lg border bg-card p-3.5 md:px-4.5">
      {more.clocks.map((c) => <ClockNote key={c.day} {...c} here={here} />)}
      {rows.filter((r) => r.schedule.state === "unreadable").map((r) => <Unreadable key={r.schedule.id} row={r} doing={doing} />)}
      {busy && <BusyNote busy={busy} only={narrowed} onOnly={onOnly} by={by} here={here} />}
      {parts.length === 0 && <Say icon={CalendarX} title={`Nothing runs ${SPANS[by].within}`}>Select another day or a longer period.</Say>}
      {parts.length > 0 && (phone ? <InWords {...drawn} /> : <OnTracks {...drawn} width={width} />)}
      {!narrowed && <Without rows={rows} by={by} />}
      <p className="text-xs text-muted-foreground">All times are in your time zone, {zoneName(here.zone)} time.</p>
    </section>
  );
}
