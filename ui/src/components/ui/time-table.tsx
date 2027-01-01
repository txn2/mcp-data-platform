import * as React from "react";
import { TriangleAlert, Undo2, type LucideIcon } from "lucide-react";

import { useFocusAfter } from "@/lib/boardFocus";
import { cn } from "@/lib/utils";

// What happened, drawn as a table: a row for each kind of thing, a column for
// each piece of time. A place in it says how much, and opens what it was.

export interface TimePlace {
  column: number;
  changes: number;
  runs?: number;
  failed?: number;
  rolledBack?: number;
  /** "Automations, Dec 18: 25 runs, 3 failed" */
  says: string;
}

export interface TimeColumn {
  id: string;
  /** Over the column, where there is room for it. */
  label: string;
  /** The time it stands for: "Dec 18". */
  says: string;
  now?: boolean;
  /** The day it is a part of, where a column is shorter than a day. */
  day?: string;
}

export interface TimeRow {
  id: string;
  label: string;
  /** On a phone. */
  short?: string;
  icon: LucideIcon;
  places: TimePlace[];
}

interface TimeTableProps {
  caption: string;
  columns: TimeColumn[];
  rows: TimeRow[];
  /** One label in so many columns. */
  every: number;
  chosen?: { row: string; column: number } | null;
  onChoose: (row: string, column: number) => void;
  /** Shows one column alone. Left out where it is as fine as it gets. */
  onCloser?: (column: number) => void;
  /** Rows of its own over the others, such as what is planned (#3594). The names get more room then. */
  above?: React.ReactNode;
}

const OUTLINE = "outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring";
const PLACE = "relative mx-auto flex h-11 w-[calc(100%-2px)] items-center justify-center gap-px rounded-sm text-xs font-semibold tabular-nums md:h-5.5";
const LOOKS = {
  change: "bg-selected text-link",
  runs: "bg-muted text-foreground",
  failed: "bg-destructive/10 text-destructive",
  back: "border border-warn bg-warn/10 text-warn",
};
function short(n: number, narrow: boolean): string {
  const most = narrow ? 99 : 999;
  return n > most ? `${most}+` : String(n);
}

/** What stands out in a place: a failure first, then what was taken back. */
function lookOf({ runs, failed, rolledBack }: TimePlace): keyof typeof LOOKS {
  if (failed) return "failed";
  if (rolledBack) return "back";
  return runs ? "runs" : "change";
}

const NONE = { runs: 0, failed: 0, rolledBack: 0 };
const Dot = () => <span aria-hidden className="size-1.5 rounded-full bg-current" />;
/** In the corner of a place with runs: something was changed there as well. */
const AlsoChanged = ({ place: { changes, runs } }: { place: TimePlace }) => (runs && changes ? <span aria-hidden data-also="" className="absolute top-0.5 right-0.5 size-1.5 rounded-full bg-current text-link" /> : null);

function Mark({ place, narrow }: { place: TimePlace; narrow: boolean }) {
  const { changes, runs, failed, rolledBack } = { ...NONE, ...place };
  switch (lookOf(place)) {
    case "failed": return <>{failed <= (narrow ? 9 : Infinity) && <TriangleAlert aria-hidden className="size-3" />}{short(failed, narrow)}</>;
    case "back": return <><Undo2 aria-hidden className="size-3" />{rolledBack > 1 && rolledBack}</>;
    case "runs": return <>{short(runs, narrow)}</>;
    default: return changes === 1 ? <Dot /> : <>{short(changes, narrow)}</>;
  }
}

type Move = [across: number, down: number];
const MOVES: Record<string, Move> = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] };

/** The place an arrow key leads to: the next one in the row, or the nearest in the row above or below. */
export function nextPlace(rows: TimeRow[], row: string, column: number, [across, down]: Move): { row: string; column: number } | null {
  const filled = rows.filter((r) => r.places.length > 0);
  const at = filled.findIndex((r) => r.id === row);
  if (across) {
    const places = filled[at]?.places ?? [];
    const next = places[places.findIndex((p) => p.column === column) + across];
    return next ? { row, column: next.column } : null;
  }
  const to = filled[at + down];
  const near = to && [...to.places].sort((a, b) => Math.abs(a.column - column) - Math.abs(b.column - column))[0];
  return near ? { row: to.id, column: near.column } : null;
}

/** The place that Tab stops at: where the arrows last were, or the newest of the first row. */
function stopOf(rows: TimeRow[], cursor: Chosen): Chosen {
  if (rows.some((r) => r.id === cursor?.row && r.places.some((p) => p.column === cursor.column))) return cursor;
  const first = rows.find((r) => r.places.length > 0);
  return first ? { row: first.id, column: first.places[first.places.length - 1]!.column } : null;
}
type Chosen = { row: string; column: number } | null;

/** The days over columns of hours: each once, as wide as its columns. */
function daysOf(columns: TimeColumn[]): { day: string; wide: number }[] {
  const days: { day: string; wide: number }[] = [];
  for (const { day = "" } of columns) {
    const last = days[days.length - 1];
    if (last?.day === day) last.wide += 1;
    else days.push({ day, wide: 1 });
  }
  return days;
}

/** One stop for the Tab key, and arrow keys from one place to the next. */
export function TimeTable({ caption, columns, rows, every, chosen, onChoose, onCloser, above }: TimeTableProps) {
  const box = React.useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(box);
  const [cursor, setCursor] = React.useState<Chosen>(null);
  const [head, setHead] = React.useState<number | null>(null);
  const stop = stopOf(rows, cursor);
  const last = columns.length - 1;
  const names = above ? "w-28 md:w-64" : "w-22 md:w-32";
  const headStop = Math.min(head ?? last, last);

  const onKey = (e: React.KeyboardEvent, row: string, column: number) => {
    const move = MOVES[e.key];
    if (!move) return;
    e.preventDefault();
    const to = nextPlace(rows, row, column, move);
    if (!to) return;
    setCursor(to);
    focus(`${to.row}:${to.column}`);
  };
  const onHead = (e: React.KeyboardEvent, i: number) => {
    const across = MOVES[e.key]?.[0];
    if (!across) return;
    e.preventDefault();
    const to = Math.max(0, Math.min(last, i + across));
    setHead(to);
    focus(`column:${to}`);
  };
  const isAt = (at: Chosen | undefined, row: string, column: number) => at?.row === row && at.column === column;

  return (
    <div ref={box}>
      <table className="w-full table-fixed border-collapse">
        <caption className="sr-only">{caption}</caption>
        <thead>
          {columns.some((c) => c.day) && (
            <tr>
              <td className={names} />
              {daysOf(columns).map((d) => <th key={d.day} scope="colgroup" colSpan={d.wide} className="border-l px-1 pt-0.5 text-left text-xs font-semibold"><span className="block truncate">{d.day}</span></th>)}
            </tr>
          )}
          <tr>
            <td className={names} />
            {columns.map((c, i) => (
              <th key={c.id} scope="col" className={cn("relative h-11 p-0 text-xs font-medium md:h-7", c.now && "bg-selected")}>
                <ColumnHead column={c} at={i} labeled={(last - i) % every === 0} atEdge={i === last && every > 1} stop={i === headStop} onKey={onHead} onCloser={onCloser} />
              </th>
            ))}
          </tr>
        </thead>
        {above}
        <tbody>
          {rows.map(({ id, label, short: brief, icon: Icon, places }) => (
            <tr key={id} className="border-t">
              <th scope="row" className="py-0.5 pr-1 text-left font-normal"><span className="flex items-center gap-1.5"><Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" /><span className="truncate max-md:sr-only">{label}</span><span aria-hidden className="truncate md:hidden">{brief ?? label}</span></span></th>
              {columns.map((c, i) => (
                <td key={c.id} className={cn("p-0 py-0.5", c.now && "bg-selected")}>
                  <PlaceButton
                    place={places.find((p) => p.column === i)}
                    name={`${id}:${i}`}
                    narrow={columns.length > 9}
                    now={c.now}
                    on={isAt(chosen, id, i)}
                    stop={isAt(stop, id, i)}
                    onKeyDown={(e) => onKey(e, id, i)}
                    onClick={() => { setCursor({ row: id, column: i }); onChoose(id, i); }}
                  />
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function ColumnHead({ column: { label, says }, at, labeled, atEdge, stop, onKey, onCloser }: {
  column: TimeColumn;
  at: number;
  labeled: boolean;
  /** The last label has no room to its right. */
  atEdge: boolean;
  stop: boolean;
  onKey: (e: React.KeyboardEvent, i: number) => void;
  onCloser?: (column: number) => void;
}) {
  if (!onCloser) return <span className={cn("whitespace-nowrap", atEdge && "absolute right-0 bottom-1.5")}>{labeled ? label : <span className="sr-only">{says}</span>}</span>;
  return (
    <button type="button" data-focus={`column:${at}`} tabIndex={stop ? 0 : -1} title={`${says}. Show details`} aria-label={`${labeled ? `${label}: ` : ""}${says}. Show details`} className={cn("flex size-full items-center justify-center rounded-sm text-link hover:underline", OUTLINE)} onKeyDown={(e) => onKey(e, at)} onClick={() => onCloser(at)}>
      <span aria-hidden className={cn("whitespace-nowrap", atEdge && labeled && "absolute right-0")}>{labeled ? label : "·"}</span>
    </button>
  );
}

function PlaceButton({ place, name, narrow, now, on, stop, ...act }: { place?: TimePlace; name: string; narrow: boolean; now?: boolean; on: boolean; stop: boolean } & Pick<React.ComponentProps<"button">, "onKeyDown" | "onClick">) {
  if (!place) return null;
  const both = Boolean(place.runs) && place.changes > 0;
  return (
    <button type="button" data-focus={name} tabIndex={stop ? 0 : -1} aria-pressed={on} aria-label={place.says} title={place.says} className={cn(PLACE, LOOKS[lookOf(place)], OUTLINE, now && "bg-card", on && "ring-2 ring-primary")} {...act}>
      <Mark place={place} narrow={narrow} />
      <AlsoChanged place={place} />
      {both && <span aria-hidden className="absolute top-0.5 right-0.5 size-1.5 rounded-full bg-primary" />}
    </button>
  );
}

const KEYS: [TimePlace, string][] = [
  [{ column: 0, changes: 1, says: "" }, "one change"],
  [{ column: 1, changes: 4, says: "" }, "several"],
  [{ column: 2, changes: 0, runs: 24, says: "" }, "runs"],
  [{ column: 3, changes: 0, runs: 9, failed: 3, says: "" }, "runs that failed"],
  [{ column: 4, changes: 1, rolledBack: 1, says: "" }, "rolled back"],
  [{ column: 5, changes: 1, runs: 24, says: "" }, "runs and a change to the automation"],
];

/** What the marks of the table mean. */
export function TimeTableKey({ children }: { children?: React.ReactNode }) {
  return (
    <p className="flex flex-wrap items-center gap-x-3.5 gap-y-1 text-xs text-muted-foreground">
      {KEYS.map(([place, says]) => <span key={says} className="flex items-center gap-1.5"><span aria-hidden className={cn("relative flex h-5 min-w-6 items-center justify-center gap-px rounded-sm px-1 font-semibold tabular-nums", LOOKS[lookOf(place)])}><Mark place={place} narrow={false} /><AlsoChanged place={place} /></span>{says}</span>)}
      {children}
    </p>
  );
}
