import { useMemo, useRef, useState, type KeyboardEvent } from "react";
import { scaleTime } from "d3-scale";
import type { TimelineMarks } from "@/api/portal/hooks/projectTimeline";
import { useElementWidth } from "@/hooks/useElementWidth";
import { cn } from "@/lib/utils";
import { dayOpened, marksOf, rowsOf, step, type ChartMark, type Opened } from "./chartModel";
import { lane, momentsOf, zoomed, type PlacedMoment, type Range } from "./timelineState";
import { ticksOf } from "./timelineWords";
import { shifted, useDragAndZoom, useLiveRange } from "./useLiveRange";

// TimelineChart is a project's life in a drawing (#3159): one row for each kind
// of work with a change in the range, a mark where something changed, and the
// runs of each day. It is dragged and zoomed by hand, by wheel, by pinch and by
// keyboard.

const AXIS = 26;
const ROW = 46;
const FOOT = 18;
/** How far + and - zoom. */
export const ZOOM = 1.6;

interface Props {
  marks: TimelineMarks;
  range: Range;
  now: number;
  selected?: string;
  phone: boolean;
  onRange: (r: Range) => void;
  onOpen: (o: Opened) => void;
}

type Scale = (at: number) => number;

export function TimelineChart({ marks, range, now, selected, phone, onRange, onOpen }: Props) {
  const host = useRef<HTMLDivElement>(null);
  const width = useElementWidth(host, phone ? 340 : 1000);
  const left = phone ? 96 : 126;
  const right = width - 22;
  const { live, move } = useLiveRange(range, onRange);
  const drag = useDragAndZoom(host, live, move, left, right - left);
  const scale = scaleTime().domain([new Date(live[0]), new Date(live[1])]).range([left, right]);
  const x: Scale = (at) => scale(new Date(at));
  const rows = useMemo(() => rowsOf(marks), [marks]);
  const drawn = marksOf(marks, rows, x, [left - 8, right + 8]);
  const height = AXIS + Math.max(1, rows.length) * ROW + FOOT;
  const [focus, setFocus] = useState<string | null>(null);
  const tabStop = drawn.find((m) => m.key === focus)?.key ?? drawn[0]?.key;

  // The click that ends a drag opens nothing.
  const click = (o: Opened | undefined) => {
    if (o && !drag.dragged.current) onOpen(o);
  };
  const onKeyDown = (e: KeyboardEvent) => {
    const at = drawn.find((m) => m.key === focus);
    const act = keyAction(e.key, drawn, at, move);
    if (!act) return;
    e.preventDefault();
    const next = act();
    if (!next) return;
    setFocus(next.key);
    host.current?.querySelector<SVGGElement>(`[data-mark="${CSS.escape(next.key)}"]`)?.focus();
  };

  return (
    <div
      ref={host}
      role="group"
      aria-label="Timeline of the project"
      tabIndex={drawn.length ? -1 : 0}
      className="cursor-grab touch-pan-y overflow-hidden select-none active:cursor-grabbing"
      onKeyDown={onKeyDown}
      onPointerDown={drag.onPointerDown}
      onPointerMove={drag.onPointerMove}
      onPointerUp={drag.onPointerUp}
      onPointerCancel={drag.onPointerCancel}
    >
      <svg width={width} height={height} className="block">
        <Axis ticks={ticksOf(live, scale.ticks(phone ? 3 : 8))} x={x} height={height - FOOT} />
        {rows.map((kind, i) => (
          <g key={kind}>
            <line x1={0} x2={width} y1={AXIS + (i + 1) * ROW} y2={AXIS + (i + 1) * ROW} className="stroke-border" />
            <text x={4} y={AXIS + i * ROW + ROW / 2 + 4} fontSize={13} className="fill-foreground">
              {lane(kind).label}
            </text>
          </g>
        ))}
        <clipPath id="timeline-plot">
          <rect x={left - 16} y={0} width={right - left + 32} height={height} />
        </clipPath>
        <g clipPath="url(#timeline-plot)">
          <RunBars marks={marks} top={AXIS + rows.indexOf("automation") * ROW} x={x} onOpen={(at) => click(dayOpened(marks, at))} />
          {momentsOf(x(Date.parse(marks.created_at)), x(now), [left, right]).map((m) => (
            <Moment key={m.word} {...m} height={height} className={m.word === "Today" ? "text-destructive" : "text-muted-foreground"} />
          ))}
          {drawn.map((m) => (
            <Mark
              key={m.key}
              mark={m}
              color={lane(rows[m.row]!).color}
              selected={m.opens.key === selected}
              tabIndex={m.key === tabStop ? 0 : -1}
              onFocus={() => setFocus(m.key)}
              onClick={() => click(m.opens)}
              onOpen={() => onOpen(m.opens)}
            />
          ))}
        </g>
      </svg>
    </div>
  );
}

/** keyAction is what a key does: an arrow moves to the next mark that way, or the range where there is none, and + and - zoom. */
function keyAction(key: string, drawn: ChartMark[], at: ChartMark | undefined, move: (next: (r: Range) => Range) => void): (() => ChartMark | void) | null {
  if (key === "+" || key === "=") return () => move((r) => zoomed(r, 1 / ZOOM));
  if (key === "-" || key === "−") return () => move((r) => zoomed(r, ZOOM));
  if (!key.startsWith("Arrow")) return null;
  const next = at && step(drawn, at, key);
  if (next) return () => next;
  const by = { ArrowLeft: -0.2, ArrowRight: 0.2 }[key];
  return by ? () => move((r) => shifted(r, by * (r[1] - r[0]))) : null;
}

function Axis({ ticks, x, height }: { ticks: { at: number; text: string }[]; x: Scale; height: number }) {
  return (
    <g aria-hidden="true">
      {ticks.map((t) => (
        <g key={t.at}>
          <line x1={x(t.at)} x2={x(t.at)} y1={AXIS - 4} y2={height} className="stroke-border" />
          <text x={x(t.at)} y={15} fontSize={12} textAnchor="middle" className="fill-muted-foreground">
            {t.text}
          </text>
        </g>
      ))}
    </g>
  );
}

/** Moment is a dashed line across every row: the project's creation, and today. */
function Moment({ at: px, word, text, end, height, className }: PlacedMoment & { height: number; className: string }) {
  return (
    <g className={className}>
      <line x1={px} x2={px} y1={AXIS - 4} y2={height - 4} stroke="currentColor" strokeWidth={1.5} strokeDasharray="4 3" />
      <text x={text} y={height - 4} fontSize={11} textAnchor={end ? "end" : "start"} fill="currentColor">
        {word}
      </text>
    </g>
  );
}

const BAR = 18;

/** RunBars is how many runs each day held, the tallest day filling the row's lower part. */
function RunBars({ marks, top, x, onOpen }: { marks: TimelineMarks; top: number; x: Scale; onOpen: (at: number) => void }) {
  const most = Math.max(1, ...marks.days.map((d) => d.runs));
  return (
    <g className={lane("automation").color} data-testid="run-bars">
      {marks.days.map((d) => {
        const from = x(Date.parse(d.from));
        const tall = Math.max(3, (d.runs / most) * BAR);
        return (
          <rect
            key={d.from}
            x={from + 0.5}
            y={top + ROW - 3 - tall}
            width={Math.max(1.5, x(Date.parse(d.to)) - from - 1.5)}
            height={tall}
            fill="currentColor"
            opacity={0.4}
            className="cursor-pointer"
            onClick={() => onOpen(Date.parse(d.from))}
          >
            <title>{`${d.runs === 1 ? "1 run" : `${d.runs} runs`}${d.failed ? `, ${d.failed} failed` : ""}`}</title>
          </rect>
        );
      })}
    </g>
  );
}

interface MarkProps {
  mark: ChartMark;
  color: string;
  selected: boolean;
  tabIndex: number;
  onFocus: () => void;
  onClick: () => void;
  onOpen: () => void;
}

function Mark({ mark, color, selected, tabIndex, onFocus, onClick, onOpen }: MarkProps) {
  const y = AXIS + mark.row * ROW + (mark.shape === "failed" ? 12 : ROW / 2);
  return (
    <g
      role="button"
      tabIndex={tabIndex}
      aria-label={mark.label}
      aria-pressed={selected}
      data-mark={mark.key}
      transform={`translate(${mark.x} ${y})`}
      className={cn("group cursor-pointer outline-none", mark.shape === "failed" ? "text-destructive" : color)}
      onFocus={onFocus}
      onClick={onClick}
      onKeyDown={(e) => {
        if (e.key !== "Enter" && e.key !== " ") return;
        e.preventDefault();
        onOpen();
      }}
    >
      <title>{mark.label}</title>
      <circle r={17} fill="transparent" strokeWidth={2} className="group-focus-visible:stroke-ring" />
      <Shape mark={mark} selected={selected} />
    </g>
  );
}

function Shape({ mark, selected }: { mark: ChartMark; selected: boolean }) {
  const line = selected ? 4 : 2.5;
  switch (mark.shape) {
    case "failed":
      return <path d="M-5 -5L5 5M5 -5L-5 5" stroke="currentColor" strokeWidth={line} />;
    case "rollback":
      return <rect x={-6} y={-6} width={12} height={12} transform="rotate(45)" stroke="currentColor" strokeWidth={line} className="fill-card" />;
    case "several":
      return (
        <>
          <circle r={mark.count > 99 ? 16 : 13} stroke="currentColor" strokeWidth={selected ? 4 : 2} className="fill-card" />
          <text y={4} fontSize={12} fontWeight={600} textAnchor="middle" className="fill-foreground">
            {mark.count > 999 ? "999+" : mark.count}
          </text>
        </>
      );
    default:
      return <circle r={selected ? 8 : 6} fill="currentColor" />;
  }
}
