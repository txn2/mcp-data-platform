import { useState } from "react";
import { CalendarX, ChevronLeft, ChevronRight, Clock, TriangleAlert, type LucideIcon } from "lucide-react";

import type { Span, TimelineMore, TimelineRow } from "@/api/automations/schedules";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { boxClass } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Say } from "@/components/ui/say";
import { useIsMobile } from "@/hooks/useIsMobile";
import { zoneName } from "@/lib/fieldTime";
import { clockChanges, dayNumber } from "@/lib/scheduleCron";
import type { TimelineSpan } from "@/lib/scheduleTimeline";
import { dayText, listed, timeOf, type Here } from "@/lib/scheduleWords";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { inText, quoted, titleOf } from "../words";
import { ByDay } from "./ByDay";
import { Axis, DrawnRow, Key, Starts } from "./Drawing";
import type { ScheduleDoing } from "./ScheduleDetail";
import { dayId, dayOf } from "./scheduleText";
import { captionOf, FIRST_DAY, hasRuns, inOrder, LAST_DAY, moved, SPANS } from "./spans";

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
      <SegmentedControl label="How much time" value={shown.by} onChange={(by) => shown.onShow({ by })} options={(Object.keys(SPANS) as Span[]).map((v) => ({ value: v, label: SPANS[v].label, text: SPANS[v].label }))} />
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

type Busy = NonNullable<TimelineMore["busy"]>;

function BusyNote({ busy, only, onOnly, span, here }: { busy: Busy; only: boolean; onOnly: (on: boolean) => void; span: TimelineSpan; here: Here }) {
  const at = new Date(busy.at).getTime();
  const when = span.days === 1 ? timeOf(at, here.zone) : `${dayText(dayNumber(at, here.zone), here)}, ${timeOf(at, here.zone)}`;
  if (only) return <p className="flex flex-wrap items-center gap-x-3"><b>Only automations that start on {when}</b><Button type="button" variant="link" className="px-0" onClick={() => onOnly(false)}>Show all</Button></p>;
  return <Warns>{sayCount(busy.automations)} automations {at > here.now ? "start" : "started"} at the same minute: {when}. <Button type="button" variant="link" className="ml-1.5 px-0" onClick={() => onOnly(true)}>Show them</Button></Warns>;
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
  more: TimelineMore;
  shown: Shown;
  span: TimelineSpan;
  here: Here;
  doing: ScheduleDoing;
}

function Drawn({ rows, more, shown: { by }, span, here, doing }: Props) {
  const [open, setOpen] = useState<string | null>(null);
  const [limit, setLimit] = useState(FIRST);
  const own = { span, here };
  return (
    <>
      <Starts starts={more.starts} by={by} rows={rows} {...own} />
      <Axis by={by} {...own} />
      <ul>
        {rows.slice(0, limit).map((r) => (
          <DrawnRow key={r.schedule.id} row={r} {...own} open={open === r.schedule.id} onOpen={() => setOpen(open === r.schedule.id ? null : r.schedule.id)} caption={captionOf(span, here)} doing={doing} />
        ))}
      </ul>
      {rows.length > limit && <Button type="button" variant="link" className="justify-self-start px-0" onClick={() => setLimit(limit + MORE)}>Show more schedules ({sayCount(rows.length - limit)} left)</Button>}
      <Key rows={rows} />
    </>
  );
}

/** When the automations run: past runs with how they went, and planned ones (#3400). */
export function Timeline(props: Props) {
  const { rows, more, shown, span, here, doing } = props;
  const phone = useIsMobile();
  const [only, setOnly] = useState("");
  const { busy } = more;
  const narrowed = busy !== undefined && only === busy.at;
  const listedRows = inOrder(narrowed ? rows.filter((r) => busy.schedules.includes(r.schedule.id)) : rows);
  const inView = { ...props, rows: listedRows };
  return (
    <section aria-label="Timeline" className="grid grid-cols-[minmax(0,1fr)] gap-3 rounded-lg border bg-card p-3.5 md:px-4.5">
      {more.clocks.map((c) => <ClockNote key={c.day} {...c} here={here} />)}
      {rows.filter((r) => r.schedule.state === "unreadable").map((r) => <Unreadable key={r.schedule.id} row={r} doing={doing} />)}
      {busy && <BusyNote busy={busy} only={narrowed} onOnly={(on) => setOnly(on ? busy.at : "")} span={span} here={here} />}
      {listedRows.length === 0 && <Say icon={CalendarX} title={`Nothing runs ${SPANS[shown.by].within}`}>Look at another day or a longer time.</Say>}
      {listedRows.length > 0 && (phone ? <ByDay {...inView} caption={captionOf(span, here)} /> : <Drawn {...inView} />)}
      <Without rows={rows} by={shown.by} />
      <p className="text-xs text-muted-foreground">All times are in your time zone, {zoneName(here.zone)} time.</p>
    </section>
  );
}

