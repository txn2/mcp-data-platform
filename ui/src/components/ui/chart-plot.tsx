import * as React from "react";

import { useChartMoments } from "@/hooks/useChartMoments";
import { useElementWidth } from "@/hooks/useElementWidth";
import { formatCount, labelled, linePath, lonePoints, middle, ticks, total, type ChartMoment, type Measured } from "@/lib/chart";
import { stillOpen } from "@/lib/chartTime";
import { cn } from "@/lib/utils";
import {
  ChartFrame, ChartNote, ChartReadout, ChartSlider, ChartTable, missingFill, toneColor, toneFill,
  type ChartFrameProps, type ChartTone, type Reading,
} from "./chart";

export interface ChartSeries {
  name: string;
  tone: ChartTone;
  /** One for each moment. */
  values: readonly Measured[];
  /** What stands for the whole time when it is not the sum: a usual time, or how
   * much there is now. null: there is none. */
  overall?: Measured;
}

export interface ChartProps extends ChartFrameProps {
  /** Bars are parts of a whole, at most four, with what went wrong last so that it
   * is on top. Lines are levels that go up and down, at most three. */
  kind: "bars" | "lines";
  moments: readonly ChartMoment[];
  series: readonly ChartSeries[];
  /** "day", "hour", "15 minutes". */
  step?: string;
  /** What the whole time is called: "Last 7 days". */
  period: string;
  format?: (n: number) => string;
  /** Shorter numbers for the side of the chart. */
  axis?: (n: number) => string;
  /** The numbers of the lines behind the chart, for a unit that is not decimal. */
  scale?: (largest: number) => number[];
  /** A line the values should stay under. */
  limit?: { value: number; label: string };
  /** Why some moments were not measured: "This portal was being updated." */
  missingWhy?: string;
  /** For a series that can have no value although it was measured, such as a time
   * when nothing ran: the word for one moment, and a sentence for some and all. */
  nothing?: { word: string; some?: string; all: string };
  /** Goes to what a bar counts. Leave it out where single ones are not kept. */
  open?: { label: (i: number) => string; run: (i: number) => void };
  height?: number;
}

const HEIGHT = 170;

const upper = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** What a chart says about its moments, in the line above it, its table and to a
 * screen reader. */
function wordsOf({ kind, moments, series, period, nothing, format = formatCount }: ChartProps) {
  const none = (i: number) => (moments[i]!.missing || !nothing ? "no data" : nothing.word);
  const at = (s: ChartSeries, i: number) => {
    const v = s.values[i] ?? null;
    return v === null ? none(i) : format(v);
  };
  const whole = (s: ChartSeries) => {
    const measured = s.values.some((v) => v !== null);
    if (s.overall === undefined && measured) return format(total(s.values));
    if (s.overall !== undefined && s.overall !== null) return format(s.overall);
    return nothing ? "" : "no data";
  };
  const keyed = kind === "lines" || series.length > 1;
  const readings = (i: number | null): Reading[] =>
    series.map((s) => ({ name: s.name, tone: keyed ? s.tone : undefined, value: i === null ? whole(s) : at(s, i) }));
  return {
    none,
    at,
    readings,
    when: (i: number | null) => (i === null ? period : moments[i]!.name),
    says: (i: number | null) => (i === null ? "Nothing selected" : `${moments[i]!.name}: ${series.map((s) => `${s.name} ${at(s, i)}`).join(", ")}`),
  };
}

function Bar({ i, series, sum, top }: { i: number; series: readonly ChartSeries[]; sum: number; top: number }) {
  // Nothing at all still has a mark, so that it does not look like a gap.
  if (sum === 0) return <i className="w-[min(68%,1.625rem)] border-t-2 border-input" />;
  return (
    <span className="flex w-[min(68%,1.625rem)] flex-col-reverse gap-0.5 overflow-hidden rounded-t-sm" style={{ height: `${(sum / top) * 100}%` }}>
      {series.map((s) => {
        const v = s.values[i];
        return v ? <i key={s.name} data-part={s.name} className="block min-h-0.5" style={{ flex: v, ...toneFill(s.tone) }} /> : null;
      })}
    </span>
  );
}

function Lines({ series, top, at }: { series: readonly ChartSeries[]; top: number; at: number | null }) {
  const dots = (s: ChartSeries) => (at === null ? lonePoints(s.values) : [at]).filter((i) => s.values[i] != null);
  return (
    <>
      <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden className="pointer-events-none absolute inset-0 size-full overflow-visible">
        {series.map((s) => (
          <path key={s.name} d={linePath(s.values, top)} fill="none" stroke={toneColor(s.tone)} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
        ))}
      </svg>
      {series.flatMap((s) =>
        dots(s).map((i) => (
          <i
            key={`${s.name}-${i}`}
            data-dot
            className="pointer-events-none absolute size-2.5 -translate-1/2 rounded-full border-2 border-card"
            style={{ left: `${middle(i, s.values.length)}%`, top: `${100 - (s.values[i]! / top) * 100}%`, background: toneColor(s.tone) }}
          />
        )),
      )}
    </>
  );
}

/** The names of some moments under the drawing. The last may stand a little to the
 * left of its place rather than leave the box. */
function MomentLabels({ moments }: { moments: readonly ChartMoment[] }) {
  const box = React.useRef<HTMLDivElement>(null);
  const width = useElementWidth(box, 600);
  const longest = Math.max(1, ...moments.map((m) => m.short.length));
  const half = `${longest / 4}em`;
  return (
    <div ref={box} aria-hidden className="relative h-5 text-xs text-muted-foreground">
      {labelled(moments.length, width, longest).map((i) => (
        <span key={moments[i]!.key} className="absolute -translate-x-1/2 whitespace-nowrap" style={{ left: `min(${middle(i, moments.length)}%, 100% - ${half})` }}>
          {moments[i]!.short}
        </span>
      ))}
    </div>
  );
}

const NotMeasured = ({ moments, missingWhy = "" }: Pick<ChartProps, "moments" | "missingWhy">) => (moments.some((m) => m.missing) ? <ChartNote missing>{`No data. ${missingWhy}`.trim()}</ChartNote> : null);

function Notes({ moments, series, step = "day", missingWhy, nothing }: ChartProps) {
  const empty = moments.map((m, i) => !m.missing && series.every((s) => (s.values[i] ?? null) === null));
  const some = nothing && empty.some(Boolean);
  const all = some && empty.every(Boolean);
  return (
    <>
      <NotMeasured moments={moments} missingWhy={missingWhy} />
      {some && <ChartNote>{all ? nothing.all : (nothing.some ?? `Gaps in the line mean ${nothing.word}.`)}</ChartNote>}
      {moments[moments.length - 1]?.open && <ChartNote>{stillOpen(step)}</ChartNote>}
    </>
  );
}

function sums({ kind, moments, series }: ChartProps): number[] {
  return moments.map((_, i) => {
    const here = series.map((s) => s.values[i] ?? 0);
    return kind === "bars" ? total(here) : Math.max(0, ...here);
  });
}

/** The columns a pointer finds its moment by, with a bar in each for a bar chart. */
function Columns({ kind, moments, series, all, top, at }: ChartProps & { all: number[]; top: number; at: number | null }) {
  return (
    <div className="absolute inset-0 flex">
      {moments.map((m, i) => (
        <div
          key={m.key}
          data-moment={i}
          data-chosen={at === i || undefined}
          className={cn(
            "flex h-full min-w-0 flex-1 cursor-pointer flex-col items-center justify-end hover:bg-primary/12 data-chosen:bg-primary/12 data-chosen:inset-ring data-chosen:inset-ring-primary",
            m.missing && missingFill,
            m.open && "[&>*]:opacity-60",
          )}
        >
          {kind === "bars" && !m.missing && <Bar i={i} series={series} sum={all[i]!} top={top} />}
        </div>
      ))}
    </div>
  );
}

function PlotTable(props: ChartProps & { words: ReturnType<typeof wordsOf> }) {
  const { title, moments, series, words } = props;
  const rows = moments.map((m, i) => ({
    key: m.key,
    name: m.name,
    cells: series.map((s) => (s.values[i] == null ? <span className="text-xs text-muted-foreground">{upper(words.none(i))}</span> : words.at(s, i))),
  }));
  // The newest first: that is what people look for.
  return <ChartTable title={title} head="Time" columns={series.map((s) => s.name)} rows={rows.reverse()} />;
}

/** The numbers at the side, the lines behind, the bars or lines and the limit. */
function Drawing(props: ChartProps & { all: number[]; at: number | null }) {
  const { kind, moments, series, format = formatCount, axis = format, scale, limit, height = HEIGHT, all, at } = props;
  const largest = Math.max(0, limit?.value ?? 0, ...all);
  // There is no half of a call, so no line is drawn there.
  const lines = scale?.(largest) ?? ticks(largest, all.every(Number.isInteger));
  const top = lines[lines.length - 1]!;
  const up = (v: number) => ({ bottom: `${(v / top) * 100}%` });
  const longest = Math.max(...lines.map((v) => axis(v).length));
  return (
    <>
      <div aria-hidden className="relative text-xs text-muted-foreground tabular-nums" style={{ height, width: `${longest * 0.58}em` }}>
        {lines.map((v) => <span key={v} className="absolute right-0 translate-y-1/2 leading-none whitespace-nowrap" style={up(v)}>{axis(v)}</span>)}
      </div>
      <div className="relative" style={{ height }}>
        {lines.map((v) => <div key={v} className={cn("absolute inset-x-0 h-px", v ? "bg-border" : "bg-input")} style={up(v)} />)}
        <Columns {...props} top={top} />
        {kind === "lines" && <Lines series={series} top={top} at={at} />}
        {limit && (
          <div className="pointer-events-none absolute inset-x-0 border-t-2 border-dashed border-destructive" style={up(limit.value)}>
            <span className="absolute right-0 bottom-1 bg-card px-0.75 text-xs text-destructive">{limit.label}</span>
          </div>
        )}
      </div>
      <span />
      <MomentLabels moments={moments} />
    </>
  );
}

/**
 * Something over time, as stacked bars or as lines. The line above it says what
 * the chosen time comes to, and reads out any moment. For fewer than three
 * moments write the numbers instead.
 */
export function Chart(props: ChartProps) {
  const { title, sub, loading, failed, onRetry, bare, kind, moments, step = "day", open, height = HEIGHT } = props;
  const count = moments.length;
  const all = sums(props);
  /** What stands behind a moment, unless there is nothing. */
  const behind = (i: number | null) =>
    i !== null && open && all[i]! > 0 ? { label: open.label(i), run: () => open.run(i) } : undefined;
  const state = useChartMoments({ keys: moments.map((m) => m.key), start: count - 1, onEnter: (i) => behind(i)?.run() });
  const words = wordsOf(props);
  const frame = { title, sub, loading, failed, onRetry, bare, height: height + 50 };
  if (count === 0) {
    return <ChartFrame {...frame}><p className="py-2.5 text-muted-foreground">{props.nothing?.all ?? "No data in this period."}</p></ChartFrame>;
  }
  const { at, read } = state;
  const readout = (
    <ChartReadout when={words.when(read)} readings={words.readings(read)} line={kind === "lines"} moments={state} count={count} step={step} open={behind(at)} />
  );
  return (
    <ChartFrame {...frame} readout={readout} table={<PlotTable {...props} words={words} />}>
      <ChartSlider title={title} says={words.says(at)} moments={state} count={count} step={step} className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-2 pt-1.5">
        <Drawing {...props} all={all} at={at} />
      </ChartSlider>
      <Notes {...props} />
    </ChartFrame>
  );
}
