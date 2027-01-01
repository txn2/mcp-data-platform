import { useState } from "react";
import { ChevronDown, ChevronRight, Layers } from "lucide-react";

import type { ProjectDate } from "@/api/portal/hooks/projectDates";
import type { PlannedLine, TimelinePlanned } from "@/api/portal/hooks/projectTimeline";
import type { WorkState } from "@/api/portal/hooks/work";
import { Button, IconButton } from "@/components/ui/button";
import { inApp } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { daysTo, sayDates } from "../dates/dateWords";
import { DateIcon } from "../dates/DateList";
import { LinkTo } from "../parts";
import { toProject, type Navigate } from "../words";
import { sayDay, stateOf, today } from "../work/workWords";
import { DAY } from "./timeWords";

// What is planned, in the drawing of a project's timeline (#3594): each epic
// and work item from its start to its due date, and the project's dates, over
// what happened in the same columns.

/** Where a work item stands, where its word is said elsewhere. */
export function StateIcon({ state, className }: { state: WorkState; className?: string }) {
  const { icon: Icon, look } = stateOf(state);
  return <Icon aria-hidden className={cn("size-4 shrink-0", look, className)} />;
}

/** With more rows than this, the epics start folded. */
const MANY = 40;

const LOOKS = {
  late: "border-destructive bg-error-surface",
  open: "border-primary bg-primary/20",
  blocked: "border-warn bg-warn-surface",
  closed: "border-input bg-muted",
};
type Look = keyof typeof LOOKS;
/** The part of an epic that is closed. */
const FILLS: Record<Look, string> = { late: "bg-destructive/25", open: "bg-primary/40", blocked: "", closed: "" };
const isClosed = (x: PlannedLine) => x.closed || x.state === "closed";
const lookOf = (x: PlannedLine): Look => (x.late ? "late" : isClosed(x) ? "closed" : x.state === "blocked" ? "blocked" : "open");

/** "Dec 5 to Dec 14", "due Dec 14", "from Dec 5" */
export function sayPlan({ start, due }: Pick<PlannedLine, "start" | "due">): string {
  if (start && due) return `${sayDay(start)} to ${sayDay(due)}`;
  return due ? `due ${sayDay(due)}` : start ? `from ${sayDay(start)}` : "no dates";
}
const inWords = (x: PlannedLine) => [`${x.reference} ${x.title}`, sayPlan(x), x.late ? "overdue" : x.state && stateOf(x.state).title.toLowerCase(), x.counts && `${x.counts.closed} of ${x.counts.total} closed`].filter(Boolean).join(", ");

/** Where a day starts, as a part of the width of all columns. They need not be of one length. */
function placing(cuts: string[]) {
  const at = cuts.map((c) => Date.parse(c));
  const n = at.length - 1;
  return (day: string, after = 0): number => {
    const t = Date.parse(`${day}T00:00:00`) + after * DAY;
    if (t <= at[0]!) return 0;
    if (t >= at[n]!) return 1;
    const i = at.findIndex((_, k) => t < at[k + 1]!);
    return (i + (t - at[i]!) / (at[i + 1]! - at[i]!)) / n;
  };
}
type Place = ReturnType<typeof placing>;
const percent = (part: number) => `${(part * 100).toFixed(3)}%`;
const across = (from: number, to: number) => ({ left: percent(from), width: percent(Math.max(to - from, 0.004)) });

export function PlannedRows({ planned, project, cuts, below = "Activity", onDate, onNavigate }: { planned: TimelinePlanned; project: string; cuts: string[]; /** What stands over the rows under it. */ below?: string; /** Changes a date of the project. Left out for a reader who may not. */ onDate?: (date: ProjectDate) => void; onNavigate: Navigate }) {
  const [folds, setFolds] = useState<Record<string, boolean>>({});
  const { lines, dates } = planned;
  const place = placing(cuts);
  const wide = cuts.length - 1;
  const epics = lines.filter((x) => x.kind === "epic");
  const alone = lines.filter((x) => x.kind === "work_item" && !epics.some((e) => e.id === x.epic));
  const ground = <Ground place={place} dates={dates} />;
  const row = (x: PlannedLine, fold?: { open: boolean; onFlip: () => void }) => <Row key={x.id} line={x} project={project} wide={wide} place={place} ground={ground} fold={fold} onNavigate={onNavigate} />;
  return (
    <tbody>
      <Heading wide={wide}>Planned</Heading>
      {dates.map((d) => (
        <tr key={d.id} className="border-t">
          <th scope="row" className="py-0.5 pr-2 text-left font-normal"><span className="flex min-h-7 items-center gap-1.5 max-md:text-xs"><DateIcon date={d} /><span className="grid min-w-0"><DateName date={d} onChange={onDate && d.project === project ? () => onDate(d) : undefined} onNavigate={onNavigate} />{d.project !== project && <span className="truncate text-xs text-muted-foreground">{d.project_name}</span>}</span></span></th>
          <td colSpan={wide} className="relative p-0">
            {ground}
            {d.last
              ? <span aria-hidden title={sayDates(d)} className="absolute inset-y-1.5 rounded-sm border border-chart-3 bg-chart-3/25" style={across(place(d.first), place(d.last, 1))} />
              : <Point at={place(d.first, 0.5)} title={sayDates(d)} className="border-chart-3 bg-chart-3" />}
          </td>
        </tr>
      ))}
      {epics.map((e) => {
        const own = lines.filter((x) => x.kind === "work_item" && x.epic === e.id);
        const open = folds[e.id] ?? lines.length + dates.length <= MANY;
        return [row(e, own.length > 0 ? { open, onFlip: () => setFolds({ ...folds, [e.id]: !open }) } : undefined), ...(open ? own.map((x) => row(x)) : [])];
      })}
      {alone.map((x) => row({ ...x, epic: undefined }))}
      <Heading wide={wide}>{below}</Heading>
    </tbody>
  );
}

/** Opens the form of a date, or the project it is changed in. */
function DateName({ date: d, onChange, onNavigate }: { date: ProjectDate; onChange?: () => void; onNavigate: Navigate }) {
  const name = <><span className="line-clamp-2 text-left md:line-clamp-1">{d.name}</span><span className="sr-only">, {sayDates(d)}</span></>;
  const title = `${d.name}, ${sayDates(d)}`;
  if (!onChange) return <LinkTo to={toProject(d.project, "/details")} onNavigate={onNavigate} title={title}>{name}</LinkTo>;
  return <Button type="button" variant="link" size="text" wrap title={title} onClick={onChange} className="justify-start font-normal text-foreground no-underline hover:text-link hover:underline max-md:min-h-11 max-md:text-xs">{name}</Button>;
}

const Heading = ({ wide, children }: { wide: number; children: string }) => <tr className="border-t"><th scope="rowgroup" colSpan={wide + 1} className="pt-2.5 pb-1 text-left text-xs font-semibold text-muted-foreground">{children}</th></tr>;

/** Today, and the dates of the project, behind a row. */
function Ground({ place, dates }: { place: Place; dates: ProjectDate[] }) {
  const now = place(today(), 0.5);
  return (
    <span aria-hidden className="pointer-events-none absolute inset-0">
      {dates.map((d) => d.last
        ? <span key={d.id} className="absolute inset-y-0 bg-chart-3/10" style={across(place(d.first), place(d.last, 1))} />
        : <span key={d.id} className="absolute inset-y-0 border-l border-dashed border-chart-3/60" style={{ left: percent(place(d.first, 0.5)) }} />)}
      {now > 0 && now < 1 && <span className="absolute inset-y-0 w-0.5 -translate-x-1/2 bg-primary" style={{ left: percent(now) }} />}
    </span>
  );
}

const Point = ({ at, title, className }: { at: number; title?: string; className: string }) => at > 0 && at < 1 && <span aria-hidden title={title} className={cn("absolute top-1/2 size-3 -translate-1/2 rotate-45 rounded-[2px] border-2", className)} style={{ left: percent(at) }} />;

function Row({ line: x, project, wide, place, ground, fold, onNavigate }: { line: PlannedLine; project: string; wide: number; place: Place; ground: React.ReactNode; fold?: { open: boolean; onFlip: () => void }; onNavigate: Navigate }) {
  const epic = x.kind === "epic";
  // An item under its epic is in the same project.
  const named = x.project !== project && (epic || !x.epic);
  const to = inApp(x.path);
  return (
    <tr className="border-t">
      <th scope="row" className="py-0.5 pr-2 text-left font-normal">
        <span className={cn("flex min-h-7 min-w-0 items-center gap-1.5 max-md:text-xs", !epic && x.epic && "md:pl-5")}>
          {epic ? <Layers aria-hidden className="size-4 shrink-0 text-muted-foreground max-md:hidden" /> : <StateIcon state={x.state!} className="max-md:hidden" />}
          <span className="grid min-w-0 flex-1">
            <LinkTo to={to} onNavigate={onNavigate} title={inWords(x)} className={cn("min-w-0", epic && "font-semibold")}><span className="line-clamp-2 md:line-clamp-1">{x.title}</span><span className="sr-only">, {inWords({ ...x, title: "" })}</span></LinkTo>
            {named && <span className="truncate text-xs text-muted-foreground">{x.project_name}</span>}
          </span>
          {fold && <Fold {...fold} of={x.title} />}
        </span>
      </th>
      <td colSpan={wide} className="relative p-0">
        {ground}
        <Bar line={x} place={place} onOpen={() => onNavigate(to)} />
      </td>
    </tr>
  );
}

function Fold({ open, onFlip, of }: { open: boolean; onFlip: () => void; of: string }) {
  const Arrow = open ? ChevronDown : ChevronRight;
  return <IconButton className="max-md:-mx-3" label={`${open ? "Hide" : "Show"} the work items of ${of}`} size="icon-sm" aria-expanded={open} onClick={onFlip}><Arrow aria-hidden /></IconButton>;
}

/** From the start to the due date. A diamond where only the due date is known. With no due date, open work has no right edge, and closed work is on the day it started. */
function Bar({ line: x, place, onOpen }: { line: PlannedLine; place: Place; onOpen: () => void }) {
  if (x.start) return <Span line={x} start={x.start} place={place} onOpen={onOpen} />;
  if (!x.due) return null;
  const at = place(x.due, 0.5);
  return <><Point at={at} title={inWords(x)} className={LOOKS[lookOf(x)]} />{x.late && <Beside from={at} to={at} late point />}</>;
}

const HEIGHTS = { epic: "h-5", work_item: "h-3" };

/** Where a bar ends: after its due date, or without one after the day it started if it is closed, and nowhere if it is open. */
function endOf(x: PlannedLine, start: string, place: Place): number {
  if (x.due) return place(x.due, 1);
  return isClosed(x) ? place(start, 1) : 1;
}

function Span({ line: x, start, place, onOpen }: { line: PlannedLine; start: string; place: Place; onOpen: () => void }) {
  const [from, to] = [place(start), endOf(x, start, place)];
  if (!x.due && to <= from) return null; // it starts outside of the time that is shown
  const counts = x.counts?.total ? x.counts : undefined;
  return (
    <>
      <span aria-hidden title={inWords(x)} onClick={onOpen} className={cn("absolute top-1/2 -translate-y-1/2 cursor-pointer overflow-clip rounded-sm border", HEIGHTS[x.kind], LOOKS[lookOf(x)], edgesOf(x, from, to))} style={across(from, to)}>
        {counts && !x.closed && <span className={cn("absolute inset-y-0 left-0", FILLS[lookOf(x)])} style={{ width: percent(doneOf(x, start, place, from, to)) }} />}
      </span>
      {(x.late || counts) && <Beside from={from} to={to} late={x.late}>{counts && `${counts.closed} of ${counts.total} closed`}</Beside>}
    </>
  );
}

/** A bar that goes on outside of the time that is shown has no end there. */
const edgesOf = (x: PlannedLine, from: number, to: number) => cn(!x.due && !isClosed(x) && "border-dashed", from === 0 && "rounded-l-none border-l-0", to === 1 && "rounded-r-none border-r-0");

/** How much of a bar is filled: as far as its work is closed, of all its days and not only of those in view. */
function doneOf({ due, counts }: PlannedLine, start: string, place: Place, from: number, to: number): number {
  if (!due || !counts || to <= from) return 0;
  const until = place(start, (counts.closed / counts.total) * (daysTo(due, start) + 1));
  return Math.max(0, until - from) / (to - from);
}

/** A word after a bar, before it where it ends at the edge, or on it where it fills the width. */
function Beside({ from, to, late, point, children }: { from: number; to: number; late?: boolean; /** After a diamond, which is drawn around its place. */ point?: boolean; children?: React.ReactNode }) {
  const after = to < 0.84;
  const on = !after && from < 0.16;
  const at = after ? { left: percent(to) } : { right: percent(1 - (on ? to : from)) };
  return (
    <span aria-hidden className={cn("pointer-events-none absolute top-1/2 flex -translate-y-1/2 gap-1.5 text-xs whitespace-nowrap", on ? "text-foreground" : "text-muted-foreground", point ? "px-3.5" : "px-2")} style={at}>
      {late && <span className="font-semibold text-destructive">Overdue</span>}
      {children && <span className="max-md:hidden">{children}</span>}
    </span>
  );
}

const KEYS: [className: string, says: string][] = [
  [LOOKS.open, "planned"],
  [LOOKS.closed, "closed"],
  [LOOKS.blocked, "blocked"],
  [LOOKS.late, "overdue"],
];

/** What the bars mean. */
export function PlannedKey() {
  return (
    <p className="flex flex-wrap items-center gap-x-3.5 gap-y-1 text-xs text-muted-foreground">
      {KEYS.map(([look, says]) => <span key={says} className="flex items-center gap-1.5"><span aria-hidden className={cn("h-3 w-6 rounded-sm border", look)} />{says}</span>)}
      <span className="flex items-center gap-2"><span aria-hidden className={cn("size-3 rotate-45 rounded-[2px] border-2", LOOKS.open)} />due date only</span>
      <span className="flex items-center gap-2"><span aria-hidden className="size-3 rotate-45 rounded-[2px] border-2 border-chart-3 bg-chart-3" />project date</span>
    </p>
  );
}
