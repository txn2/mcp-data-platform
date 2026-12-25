import type { ReactNode } from "react";

import type { MarkKind, Span, TimelineRow } from "@/api/automations/schedules";
import { Button } from "@/components/ui/button";
import type { TimelineSpan } from "@/lib/scheduleTimeline";
import type { Here } from "@/lib/scheduleWords";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { saySchedule, titleOf } from "../words";
import { ScheduleDetail, type ScheduleDoing } from "./ScheduleDetail";
import { KINDS, MARK, placeOf, sayCounts, SPANS, ticksOf, whenIn } from "./spans";

// One row for each schedule on one axis, with the runs as marks.

const TRACK = "relative block h-6 bg-[linear-gradient(var(--color-border),var(--color-border))] bg-[length:100%_1px] bg-[position:0_50%] bg-no-repeat";
const COLUMNS = "grid grid-cols-[230px_minmax(0,1fr)] items-center gap-3";
const MARKS: Record<MarkKind, string> = {
  done: "bg-ok",
  failed: "top-0 h-6 bg-destructive",
  skipped: "border-2 border-warn bg-card",
  other: "bg-muted-foreground",
  running: "bg-primary",
  planned: "border-2 border-primary bg-card",
  paused: "border border-dashed border-muted-foreground bg-card",
};

const Bar = ({ what, left, title }: { what: MarkKind; left: string; title?: string }) => <i aria-hidden className={cn("absolute top-1 -ml-0.75 h-4 w-1.5 rounded-[2px]", MARKS[what])} style={{ left }} title={title} />;
const Band = ({ off }: { off?: boolean }) => <i aria-hidden className={cn("absolute inset-x-0 top-2 h-2 rounded-[2px]", off ? "border border-dashed border-muted-foreground" : "bg-primary/35")} />;

const isOff = ({ schedule: { state } }: TimelineRow) => ["paused", "off", "ended"].includes(state);

interface DrawingProps {
  rows: TimelineRow[];
  span: TimelineSpan;
  here: Here;
}

function Marks({ row, span, here }: { row: TimelineRow } & Omit<DrawingProps, "rows">) {
  const place = placeOf(span, here.zone);
  const shown = row.band ? row.marks.filter((m) => m.what === "failed" || m.what === "skipped") : row.marks;
  return (
    <>
      {row.band && <Band off={isOff(row)} />}
      {shown.map((m) => <Bar key={`${m.at}${m.what}`} what={m.what} left={place(m.at)} title={`${whenIn(span, new Date(m.at).getTime(), here)}: ${MARK[m.what].word}`} />)}
    </>
  );
}

/** How many runs start in each part of the drawing. */
export function Starts({ starts, by, rows, span, here }: DrawingProps & { starts: number[]; by: Span }) {
  const most = Math.max(1, ...starts);
  const { bar, each } = SPANS[by];
  return (
    <div className={COLUMNS}>
      <span className="text-xs text-muted-foreground">Number of runs that start in each {each}{rows.some((r) => r.band) && ". Automations with very many runs are not counted"}</span>
      <div role="img" aria-label={`At most ${plural(Math.max(0, ...starts), "run")} in one ${each}`} className="flex h-9 items-end gap-px border-b">
        {starts.map((n, i) => <span key={i} title={`${plural(n, "run")}, from ${whenIn(span, span.from + i * bar * 3_600_000, here)}`} className="min-w-0 flex-1 rounded-t-[1px] bg-muted-foreground" style={{ height: `${(n / most) * 100}%` }} />)}
      </div>
    </div>
  );
}

export function Axis({ by, span, here }: { by: Span; span: TimelineSpan; here: Here }) {
  return (
    <div aria-hidden className={COLUMNS}>
      <span />
      <div className="relative h-5 text-xs text-muted-foreground">
        {ticksOf(by, span, here).map((t) => <span key={t.text} className="absolute whitespace-nowrap" style={{ left: t.at }}>{t.text}</span>)}
      </div>
    </div>
  );
}

interface RowProps extends Omit<DrawingProps, "rows"> {
  row: TimelineRow;
  open: boolean;
  onOpen: () => void;
  caption: string;
  doing: ScheduleDoing;
}

export function DrawnRow({ row, span, here, open, onOpen, caption, doing }: RowProps) {
  const { schedule: s } = row;
  const now = here.now >= span.from && here.now < span.to;
  return (
    <li className="border-t">
      <Button type="button" variant="ghost" wrap aria-expanded={open} className={cn(COLUMNS, "h-auto min-h-11 w-full justify-stretch rounded-none px-0 py-1.5 text-left font-normal")} onClick={onOpen}>
        <span className="grid min-w-0">
          <b className={cn("line-clamp-2 font-semibold wrap-anywhere", isOff(row) && "text-muted-foreground")}>{titleOf(s.automation)}</b>
          <span className="text-xs text-muted-foreground">{saySchedule(s)}</span>
        </span>
        <span className={TRACK}>
          <span className="sr-only">{sayCounts(row.counts)}</span>
          {now && <i aria-hidden className="absolute -top-1.5 h-9 border-l border-soft-foreground" style={{ left: placeOf(span, here.zone)(here.now) }} />}
          <Marks row={row} span={span} here={here} />
        </span>
      </Button>
      {open && <div className="pt-1 pb-3.5"><ScheduleDetail row={row} span={span} caption={caption} here={here} doing={doing} /></div>}
    </li>
  );
}

const Sign = ({ wide, children }: { wide?: boolean; children: ReactNode }) => <span className={cn("relative h-6", wide ? "w-5.5" : "w-2")}>{children}</span>;

/** What the marks on screen mean. */
export function Key({ rows }: { rows: TimelineRow[] }) {
  const used = new Set(rows.flatMap((r) => r.marks.map((m) => m.what)));
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
      {KINDS.filter((k) => used.has(k)).map((k) => <span key={k} className="inline-flex items-center gap-1.5"><Sign><Bar what={k} left="3px" /></Sign>{MARK[k].word}</span>)}
      {rows.some((r) => r.band) && <span className="inline-flex items-center gap-1.5"><Sign wide><Band /></Sign>Too many runs to show each one</span>}
    </div>
  );
}
