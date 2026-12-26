import * as React from "react";

import { formatCount, formatShare, total } from "@/lib/chart";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { ChartFrame, toneColor, type ChartFrameProps } from "./chart";

export interface BreakdownRow {
  /** Tells it from others of the same name. */
  key?: string;
  name: string;
  value: number;
  /** Beside the number, in place of its share of the whole. */
  note?: React.ReactNode;
  /** Nothing in particular is behind it: "176 other tools". */
  rest?: boolean;
}

export interface BreakdownProps extends ChartFrameProps {
  /** The largest first. */
  rows: readonly BreakdownRow[];
  /** The whole that the shares are of, when the rows are not all of it. */
  whole?: number;
  format?: (n: number) => string;
  /** How many are shown before Show all. */
  first?: number;
  /** What to say when there are none: "Nothing was refused in this time." */
  none: string;
  /** Goes to what is behind a row. */
  onOpen?: (row: BreakdownRow) => void;
  /** Between the title and the rows: what they are counted by. */
  by?: React.ReactNode;
}

function Row({ row, most, whole, format, onOpen }: Pick<BreakdownProps, "onOpen"> & { row: BreakdownRow; most: number; whole: number; format: (n: number) => string }) {
  const inside = (
    <>
      <span className={cn("min-w-0 break-words", onOpen && "text-link group-hover:underline")}>{row.name}</span>
      <span className="whitespace-nowrap tabular-nums">
        <b className="font-semibold">{format(row.value)}</b>{" "}
        <span className="text-xs text-muted-foreground">{row.note ?? formatShare(row.value, whole)}</span>
      </span>
      <span aria-hidden className="col-span-full h-1.5 overflow-hidden rounded-full bg-muted">
        <span className="block h-full min-w-0.5 rounded-full" style={{ width: `${(row.value / most) * 100}%`, background: toneColor(1) }} />
      </span>
    </>
  );
  const box = "grid w-full grid-cols-[minmax(0,1fr)_auto] content-center gap-x-3 gap-y-0.75 rounded-md px-1 py-1.5 text-left max-md:min-h-13";
  if (!onOpen) return <div className={box}>{inside}</div>;
  return (
    <button type="button" role="link" className={cn(box, "group cursor-pointer outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring")} onClick={() => onOpen(row)}>
      {inside}
    </button>
  );
}

/** Which ones, the largest first: pages, people, reasons. Its rows are already
 * read as a table, so it offers no other. */
export function Breakdown({ rows, whole, format = formatCount, first = 6, none, onOpen, by, ...frame }: BreakdownProps) {
  const [all, setAll] = React.useState(false);
  const most = Math.max(1, ...rows.map((r) => r.value));
  const shown = all ? rows : rows.slice(0, first);
  return (
    <ChartFrame {...frame} readout={by} height={Math.min(first, 6) * 42}>
      {rows.length === 0 ? (
        <p className="py-2.5 text-muted-foreground">{none}</p>
      ) : (
        <ul>
          {shown.map((r) => (
            <li key={r.key ?? r.name}><Row row={r} most={most} whole={whole ?? total(rows.map((x) => x.value))} format={format} onOpen={r.rest ? undefined : onOpen} /></li>
          ))}
        </ul>
      )}
      {rows.length > first && (
        <Button variant="link" className="justify-self-center" aria-expanded={all} onClick={() => setAll(!all)}>
          {all ? "Show fewer" : `Show all ${rows.length}`}
        </Button>
      )}
    </ChartFrame>
  );
}
