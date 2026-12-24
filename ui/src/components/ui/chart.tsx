import * as React from "react";
import { ChartColumn, ChevronLeft, ChevronRight, Table2, TriangleAlert } from "lucide-react";

import type { ChartMoments } from "@/hooks/useChartMoments";
import { nextOne, oneBefore } from "@/lib/chartTime";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { Say } from "./say";
import { Skeleton } from "./skeleton";

/**
 * What a color stands for. 1 to 3 tell lines or parts apart and mean nothing
 * else; `other` is a part that is neither good nor bad. `error` is also hatched,
 * so it is told apart without its color.
 */
export type ChartTone = 1 | 2 | 3 | "other" | "warn" | "error";

const COLORS: Record<ChartTone, string> = {
  1: "hsl(var(--chart-1))",
  2: "hsl(var(--chart-2))",
  3: "hsl(var(--chart-3))",
  other: "hsl(var(--input))",
  warn: "hsl(var(--chart-4))",
  error: "hsl(var(--destructive))",
};

export const toneColor = (tone: ChartTone) => COLORS[tone];

/** How a tone fills an area. */
export function toneFill(tone: ChartTone): React.CSSProperties {
  if (tone !== "error") return { background: COLORS[tone] };
  return { background: `repeating-linear-gradient(45deg, ${COLORS.error} 0 3px, hsl(var(--card)) 3px 4.5px)` };
}

/** How a chart draws a time that was not measured. */
export const missingFill = "bg-[repeating-linear-gradient(135deg,hsl(var(--border))_0_2px,transparent_2px_7px)]";

export interface ChartFrameProps {
  title: string;
  /** What is counted and how finely: "For each day, by answer". */
  sub?: React.ReactNode;
  loading?: boolean;
  failed?: boolean;
  onRetry?: () => void;
  /** Leaves out the box and the title, for a page that has already drawn them. */
  bare?: boolean;
}

/** Try again puts the cursor on the chart's box, since the button goes away.
 * When the answer comes it goes on to the chart, or back to the button. */
function useRetryFocus(box: React.RefObject<HTMLElement | null>, waiting: boolean) {
  const asked = React.useRef(false);
  React.useEffect(() => {
    if (waiting || !asked.current) return;
    asked.current = false;
    if (document.activeElement !== box.current) return;
    box.current?.querySelector<HTMLElement>("[data-chart-focus]")?.focus();
  }, [box, waiting]);
  return () => {
    asked.current = true;
    box.current?.focus();
  };
}

function Failed({ title, onRetry }: { title: string; onRetry?: () => void }) {
  return (
    <Say
      error
      small
      icon={TriangleAlert}
      title="Could not be loaded"
      actions={onRetry && <Button variant="outline" data-chart-focus onClick={onRetry} aria-label={`Try again: ${title}`}>Try again</Button>}
    >
      The other numbers on this page are right.
    </Say>
  );
}

function TableToggle({ title, on, onChange }: { title: string; on: boolean; onChange: (on: boolean) => void }) {
  const Icon = on ? ChartColumn : Table2;
  return (
    <Button variant="ghost" className="shrink-0" onClick={() => onChange(!on)} aria-label={`${on ? "Chart" : "Table"}: show ${title} as a ${on ? "chart" : "table"}`}>
      <Icon aria-hidden />{on ? "Chart" : "Table"}
    </Button>
  );
}

function Loading({ title, height }: { title: string; height: number }) {
  return (
    <div role="status">
      <span className="sr-only">Loading {title}</span>
      <Skeleton className="w-full motion-reduce:animate-none" style={{ height }} />
    </div>
  );
}

/** The title on the left, or what stands in its place, and the way to the table. */
function Head({ toggle, children }: { toggle: React.ReactNode; children: React.ReactNode }) {
  return (
    <div className="flex items-start gap-2.5">
      <div className="min-w-0 flex-1">{children}</div>
      {toggle}
    </div>
  );
}

function Settled({ title, sub, bare, readout, table, asTable, setAsTable, children }: Pick<ChartFrameProps, "title" | "sub" | "bare"> & {
  readout?: React.ReactNode;
  table?: React.ReactNode;
  asTable: boolean;
  setAsTable: (on: boolean) => void;
  children: React.ReactNode;
}) {
  const toggle = table && <TableToggle title={title} on={asTable} onChange={setAsTable} />;
  const above = !asTable && readout;
  return (
    <>
      {!bare && <Head toggle={toggle}><Title title={title} sub={sub} /></Head>}
      {bare ? toggle && <Head toggle={toggle}>{above}</Head> : above}
      {asTable ? table : children}
    </>
  );
}

function Title({ title, sub }: Pick<ChartFrameProps, "title" | "sub">) {
  return (
    <>
      <h3 className="text-base font-semibold break-words">{title}</h3>
      {sub && <p className="text-xs text-muted-foreground">{sub}</p>}
    </>
  );
}

/**
 * The box around every chart: its title, its numbers as a table, and what is
 * shown while they load or when they could not be loaded.
 */
export function ChartFrame({ title, sub, loading, failed, onRetry, bare, height, readout, table, children }: ChartFrameProps & {
  /** How high the drawing is, held while it loads so nothing moves. */
  height: number;
  /** The line above the drawing. */
  readout?: React.ReactNode;
  /** The same numbers as a table. */
  table?: React.ReactNode;
  children: React.ReactNode;
}) {
  const box = React.useRef<HTMLElement>(null);
  // Held here so that a table stays one when another time is chosen.
  const [asTable, setAsTable] = React.useState(false);
  const retried = useRetryFocus(box, Boolean(loading));
  const retry = onRetry && (() => {
    retried();
    onRetry();
  });
  return (
    <section
      ref={box}
      tabIndex={-1}
      aria-label={title}
      data-slot="chart"
      className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-2 outline-none", !bare && "rounded-lg border bg-card p-3.5")}
    >
      {loading || failed ? (
        <>
          {!bare && <Head toggle={null}><Title title={title} sub={sub} /></Head>}
          {loading ? <Loading title={title} height={height} /> : <Failed title={title} onRetry={retry} />}
        </>
      ) : (
        <Settled title={title} sub={sub} bare={bare} readout={readout} table={table} asTable={asTable} setAsTable={setAsTable}>{children}</Settled>
      )}
    </section>
  );
}

/** A name and its number in the line above a chart. */
export interface Reading {
  name?: string;
  value: React.ReactNode;
  tone?: ChartTone;
}

function Swatch({ tone, line }: { tone: ChartTone; line: boolean }) {
  return line ? (
    <i aria-hidden className="h-0.75 w-3.5 shrink-0 rounded-sm" style={{ background: toneColor(tone) }} />
  ) : (
    <i aria-hidden className="size-2.5 shrink-0 rounded-xs" style={toneFill(tone)} />
  );
}

/**
 * What the chart comes to, or the moment that is chosen or pointed at. It stands
 * above the drawing and never covers it, so it reads the same with a mouse, a
 * finger and a keyboard.
 */
export function ChartReadout({ when, readings, line = false, moments, count, step, open }: {
  when: string;
  readings: Reading[];
  line?: boolean;
  moments: ChartMoments;
  count: number;
  step: string;
  /** Goes to what is behind the chosen moment. */
  open?: { label: string; run: () => void };
}) {
  const { at, choose, plot, pointing } = moments;
  const box = React.useRef<HTMLDivElement>(null);
  const tallest = React.useRef(0);
  // Some moments take a line more than others. While someone points along the
  // chart the line above only grows, so the drawing does not jump about.
  React.useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    el.style.minHeight = "";
    tallest.current = pointing ? Math.max(tallest.current, el.offsetHeight) : el.offsetHeight;
    if (pointing) el.style.minHeight = `${tallest.current}px`;
  });
  const go = (to: number | null) => {
    choose(to);
    // The button that was pressed is about to go or to turn off.
    if (to === null || to === 0 || to === count - 1) plot.current?.focus();
  };
  return (
    <div ref={box} data-slot="chart-readout" className="grid min-h-14 content-start gap-0.5">
      <div className="flex flex-wrap gap-x-3.5 gap-y-0.5">
        <b className="font-semibold">{when}</b>
        {readings.map((r, i) => (
          <span key={r.name ?? i} className="inline-flex min-w-0 items-center gap-1.5 text-soft-foreground">
            {r.tone && <Swatch tone={r.tone} line={line} />}
            {r.name && <span className="min-w-0 break-words">{r.name}</span>}{" "}
            <b className="font-semibold whitespace-nowrap text-foreground tabular-nums">{r.value}</b>
          </span>
        ))}
      </div>
      {at !== null && (
        // These belong to the chosen moment, not to the one pointed at.
        <div className={cn("flex flex-wrap items-center gap-x-2", pointing && "invisible")}>
          {open && <Button variant="link" className="px-0" role="link" onClick={open.run}>{open.label}</Button>}
          <IconButton label={oneBefore(step)} disabled={at === 0} onClick={() => go(at - 1)}><ChevronLeft aria-hidden /></IconButton>
          <IconButton label={nextOne(step)} disabled={at >= count - 1} onClick={() => go(at + 1)}><ChevronRight aria-hidden /></IconButton>
          <Button variant="link" className="px-0" onClick={() => go(null)}>Show all</Button>
        </div>
      )}
    </div>
  );
}

/** The drawing itself, as one stop of the Tab key that the arrows move within. */
export function ChartSlider({ title, says, moments, count, step, wrap, className, style, children }: {
  title: string;
  /** What a screen reader says of the chosen moment. */
  says: string;
  moments: ChartMoments;
  count: number;
  step: string;
  /** Up and down go to another row. */
  wrap?: boolean;
  className?: string;
  style?: React.CSSProperties;
  children: React.ReactNode;
}) {
  const { at, plot, handlers } = moments;
  return (
    <div
      ref={plot}
      data-chart-focus
      role="slider"
      tabIndex={0}
      aria-label={`${title}. Arrow keys go ${wrap ? "to the next hour or day" : `from one ${step} to the next`}`}
      aria-valuemin={1}
      aria-valuemax={Math.max(1, count)}
      aria-valuenow={at === null ? Math.max(1, count) : at + 1}
      aria-valuetext={says}
      // Up and down on a phone still scroll the page.
      className={cn("touch-pan-y rounded-md outline-none select-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring", className)}
      style={style}
      {...handlers}
    >
      {children}
    </div>
  );
}

/** The numbers of a chart as a table, in a box of its own that scrolls. */
export function ChartTable({ title, head, columns, rows }: {
  title: string;
  head: string;
  columns: string[];
  rows: { key: string; name: string; cells: React.ReactNode[] }[];
}) {
  const cell = "border-b px-2.5 py-1.5 text-right whitespace-nowrap";
  return (
    <div tabIndex={0} role="region" aria-label={`${title}, as a table`} className="max-h-68 overflow-auto rounded-md border outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring">
      <table className="w-full tabular-nums">
        <thead className="sticky top-0 bg-card text-muted-foreground">
          <tr>
            {[head, ...columns].map((c, i) => <th key={c} scope="col" className={cn(cell, "font-medium whitespace-normal", i === 0 && "text-left")}>{c}</th>)}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.key}>
              <th scope="row" className={cn(cell, "text-left font-normal")}>{r.name}</th>
              {r.cells.map((c, i) => <td key={columns[i]} className={cell}>{c}</td>)}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** A remark under a chart. */
export function ChartNote({ missing, children }: { missing?: boolean; children: React.ReactNode }) {
  return (
    <p className="flex items-start gap-1.5 text-xs text-muted-foreground">
      {missing && <i aria-hidden className={cn("mt-1 size-2.5 shrink-0 rounded-xs border", missingFill)} />}
      <span className="min-w-0">{children}</span>
    </p>
  );
}
