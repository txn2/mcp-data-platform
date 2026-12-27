import type { ReactNode } from "react";

import type { MarkKind, Span, TimelineRow } from "@/api/automations/schedules";
import { Button } from "@/components/ui/button";
import { placeIn, type TimelineSpan } from "@/lib/scheduleTimeline";
import type { Here } from "@/lib/scheduleWords";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { titleOf } from "../words";
import { ScheduleDetail, type ScheduleDoing } from "./ScheduleDetail";
import { barAt, drawingOf, KINDS, MARK, sayCounts, sayRhythm, SPANS, ticksOf, whenIn, type Drawn, type Drawing, type Run, type Stretch } from "./spans";

// One row for each schedule on one axis: a line for each run, or a bar where
// lines would touch (#3646).

const COLUMNS = "grid grid-cols-[clamp(170px,28%,270px)_minmax(0,1fr)] items-center gap-3 pl-2";
const [PADDING, GAP, INDENT] = [36, 12, 8];
/** How wide the drawing beside the names is, in a section of this width. */
export const trackOf = (width: number) => {
  const row = width - PADDING;
  return Math.max(1, row - INDENT - GAP - Math.min(270, Math.max(170, (row - INDENT) * 0.28)));
};

const MARKS: Record<MarkKind, string> = {
  done: "bg-ok",
  failed: "top-0 h-6 bg-destructive",
  skipped: "border-2 border-warn bg-card",
  other: "bg-muted-foreground",
  running: "bg-primary",
  planned: "border-2 border-primary bg-card",
  paused: "border border-dashed border-muted-foreground bg-card",
};
const LINES: Record<MarkKind, string> = { ...MARKS, planned: "bg-primary/75", paused: "bg-muted-foreground" };
const BARS: Partial<Record<MarkKind, string>> = { done: "bg-ok/55", planned: "bg-primary/45", paused: "border border-dashed border-muted-foreground" };
const isOdd = (what: MarkKind) => what === "failed" || what === "skipped";

const Mark = ({ what, left, thin, title }: { what: MarkKind; left: string; thin?: boolean; title?: string }) => (
  <i aria-hidden data-run={what} className={cn("absolute top-1 h-4", thin && !isOdd(what) ? cn("-ml-px w-0.5", LINES[what]) : cn("-ml-0.75 w-1.5 rounded-[2px]", MARKS[what]))} style={{ left }} title={title} />
);
const Bar = ({ what, left, width }: { what: MarkKind; left: string; width: string }) => <i aria-hidden data-bar={what} className={cn("absolute top-1.5 h-3 min-w-0.5", BARS[what])} style={{ left, width }} />;

const isOff = ({ schedule: { state } }: TimelineRow) => ["paused", "off", "ended"].includes(state);
const percent = (share: number) => `${(share * 100).toFixed(3)}%`;

interface Stretched {
  span: TimelineSpan;
  here: Here;
}

function Runs({ drawing: { as, runs, bars }, span, here }: Stretched & { drawing: Drawing }) {
  const place = placeIn(span, here.zone);
  const said = (r: Run) => `${whenIn(span, r.at, here)}: ${MARK[r.what].word}`;
  const width = (b: Stretch) => percent(place(b.to) - place(b.from));
  return (
    <>
      {bars.map((b) => <Bar key={b.what} what={b.what} left={percent(place(b.from))} width={width(b)} />)}
      {runs.map((r) => <Mark key={`${r.at}${r.what}`} what={r.what} left={percent(place(r.at))} thin={as === "lines"} title={said(r)} />)}
    </>
  );
}

/** How many runs start in each part of the drawing. */
export function Starts({ starts, by, span, here, marked }: Stretched & { starts: number[]; by: Span; marked?: number }) {
  const most = Math.max(1, ...starts);
  const { bar, each } = SPANS[by];
  const held = marked === undefined ? -1 : barAt(marked, span, by);
  return (
    <div className={COLUMNS}>
      <span className="text-xs text-muted-foreground">Runs at set times that start in each {each}</span>
      <div role="img" aria-label={`At most ${plural(Math.max(0, ...starts), "run")} at set times in one ${each}`} className="flex h-9 items-end gap-px border-b">
        {starts.map((n, i) => <span key={i} title={`${plural(n, "run")}, from ${whenIn(span, span.from + i * bar * 3_600_000, here)}`} className={cn("min-w-0 flex-1 rounded-t-[1px]", i === held ? "bg-primary" : "bg-muted-foreground")} style={{ height: `${(n / most) * 100}%` }} />)}
      </div>
    </div>
  );
}

export function Axis({ by, span, here }: Stretched & { by: Span }) {
  return (
    <div aria-hidden className={COLUMNS}>
      <span />
      <div className="relative h-5 text-xs text-muted-foreground">
        {ticksOf(by, span, here).map((t) => <span key={t.text} className="absolute whitespace-nowrap" style={{ left: t.at }}>{t.text}</span>)}
      </div>
    </div>
  );
}

/** The lines of the hours or days through all rows of a part, with now, and the minute that is chosen. */
export function Grid({ by, span, here, marked }: Stretched & { by: Span; marked?: number }) {
  const place = placeIn(span, here.zone);
  const now = here.now >= span.from && here.now < span.to;
  return (
    <div aria-hidden className={cn(COLUMNS, "pointer-events-none absolute inset-0")}>
      <span />
      <div className="relative h-full">
        {ticksOf(by, span, here).map((t) => <i key={t.text} className="absolute inset-y-0 border-l" style={{ left: t.at }} />)}
        {marked !== undefined && <i data-chosen-minute="" className="absolute inset-y-0 -ml-1.75 w-3.5 border-x border-primary bg-selected" style={{ left: percent(place(marked)) }} />}
        {now && <i className="absolute inset-y-0 border-l-2 border-foreground/55" style={{ left: percent(place(here.now)) }} />}
      </div>
    </div>
  );
}

interface RowProps extends Stretched {
  drawn: Drawn;
  /** The pixels the runs are drawn on. */
  width: number;
  open: boolean;
  onOpen: () => void;
  caption: string;
  doing: ScheduleDoing;
}

export function DrawnRow({ drawn, width, span, here, open, onOpen, caption, doing }: RowProps) {
  const { row } = drawn;
  const title = titleOf(row.schedule.automation);
  const says = sayRhythm(row);
  return (
    <li className="odd:bg-muted/40">
      <Button type="button" variant="ghost" wrap aria-expanded={open} className={cn(COLUMNS, "h-auto min-h-9.5 w-full justify-stretch rounded-none py-0 pr-0 text-left font-normal")} onClick={onOpen}>
        <span className="grid min-w-0 leading-4">
          <b title={title} className={cn("truncate leading-[17px] font-medium", isOff(row) && "text-muted-foreground")}>{title}</b>
          <span title={says} className="truncate text-xs text-muted-foreground">{says}</span>
        </span>
        <span className="relative z-1 block h-6">
          <span className="sr-only">{sayCounts(row.counts)}</span>
          <Runs drawing={drawingOf(drawn, width, span.to - span.from)} span={span} here={here} />
        </span>
      </Button>
      {open && <div className="relative z-1 border-b bg-card px-2 pt-1 pb-3.5"><ScheduleDetail row={row} span={span} caption={caption} here={here} doing={doing} /></div>}
    </li>
  );
}

const Sign = ({ wide, children }: { wide?: boolean; children: ReactNode }) => <span className={cn("relative h-6", wide ? "w-5.5" : "w-2")}>{children}</span>;

/** What the marks on screen mean. */
export function Key({ rows, width, span }: { rows: Drawn[]; width: number; span: TimelineSpan }) {
  const drawings = rows.map((r) => drawingOf(r, width, span.to - span.from));
  const used = new Set(drawings.flatMap((d) => [...d.runs, ...d.bars].map((r) => r.what)));
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
      {KINDS.filter((k) => used.has(k)).map((k) => <span key={k} className="inline-flex items-center gap-1.5"><Sign><Mark what={k} left="3px" /></Sign>{MARK[k].word}</span>)}
      {drawings.some((d) => d.as === "bars") && <span className="inline-flex items-center gap-1.5"><Sign wide><Bar what="planned" left="0" width="100%" /></Sign>Runs too close together to draw one by one</span>}
    </div>
  );
}
