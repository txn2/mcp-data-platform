import { useChartMoments } from "@/hooks/useChartMoments";
import { useIsMobile } from "@/hooks/useIsMobile";
import { formatCount, hourName, level, total, WEEKDAYS, weekCells, type Measured, type WeekCell } from "@/lib/chart";
import { cn } from "@/lib/utils";
import { ChartFrame, ChartNote, ChartReadout, ChartSlider, ChartTable, missingFill, type ChartFrameProps } from "./chart";

export interface WeekChartProps extends ChartFrameProps {
  /** One for each of the 168 hours, Monday first. null: not measured. undefined:
   * not come yet. */
  values: readonly (Measured | undefined)[];
  period: string;
  /** With its unit: "84 calls". */
  format: (n: number) => string;
  /** Goes to what a cell counts. Leave it out where single ones are not kept. */
  onOpen?: (cell: WeekCell) => void;
}

// Each darker than the one before, so the order is read without color.
const SHADES = [
  "inset-ring inset-ring-border",
  "bg-[color-mix(in_srgb,hsl(var(--chart-1))_22%,hsl(var(--card)))]",
  "bg-[color-mix(in_srgb,hsl(var(--chart-1))_42%,hsl(var(--card)))]",
  "bg-[color-mix(in_srgb,hsl(var(--chart-1))_62%,hsl(var(--card)))]",
  "bg-[color-mix(in_srgb,hsl(var(--chart-1))_82%,hsl(var(--card)))]",
  "bg-[color-mix(in_srgb,hsl(var(--chart-1))_88%,hsl(var(--foreground)))]",
];

function shade(value: WeekCell["value"], most: number) {
  if (value === undefined) return "";
  return value === null ? missingFill : SHADES[level(value, most)];
}

const say = (value: WeekCell["value"], format: (n: number) => string) => {
  if (value === undefined) return "not yet";
  return value === null ? "not measured" : format(value);
};

const wholeWeek = (values: WeekChartProps["values"], format: (n: number) => string) =>
  values.every((v) => v == null) ? "not measured" : format(total(values));

function Legend({ most, hours, missing, format }: { most: number; hours: number; missing: boolean; format: (n: number) => string }) {
  return (
    <div className="flex flex-wrap items-center gap-x-1 gap-y-1.5 text-xs text-muted-foreground">
      <span>None</span>
      {SHADES.map((s) => <i key={s} aria-hidden className={cn("h-3 w-4 rounded-xs", s)} />)}
      <span>{format(most)}{hours > 1 ? " in three hours" : " in an hour"}</span>
      {missing && <span className="ml-3"><ChartNote missing>Not measured</ChartNote></span>}
    </div>
  );
}

function WeekTable({ title, cells, perDay }: { title: string; cells: WeekCell[]; perDay: number }) {
  const cell = ({ value }: WeekCell) => {
    if (value === null || value === undefined) return <><span aria-hidden>–</span><span className="sr-only">{value === null ? "Not measured" : "Not yet"}</span></>;
    return formatCount(value);
  };
  const rows = cells.slice(0, perDay).map((first, x) => ({
    key: String(first.hour),
    name: hourName(first.hour),
    cells: WEEKDAYS.map((_, day) => cell(cells[day * perDay + x]!)),
  }));
  return <ChartTable title={title} head="Hour" columns={WEEKDAYS.map((d) => d.slice(0, 3))} rows={rows} />;
}

function Row({ day, cells, first, at, most }: { day: string; cells: WeekCell[]; first: number; at: number | null; most: number }) {
  return (
    <>
      <span aria-hidden className="text-xs text-muted-foreground">{day.slice(0, 3)}</span>
      <div className="grid gap-0.5" style={{ gridTemplateColumns: `repeat(${cells.length}, minmax(0, 1fr))` }}>
        {cells.map((c, i) => (
          <div
            key={c.hour}
            data-moment={first + i}
            data-chosen={at === first + i || undefined}
            className={cn("h-11 cursor-pointer rounded-xs hover:outline hover:outline-foreground data-chosen:outline-2 data-chosen:outline-solid data-chosen:outline-offset-1 data-chosen:outline-foreground md:h-5", shade(c.value, most))}
          />
        ))}
      </div>
    </>
  );
}

/**
 * When something is used, by day and hour, to find its busy and its quiet times.
 * On a phone three hours share a cell, so that a finger can press each.
 */
export function WeekChart({ title, sub, values, period, format, onOpen, ...frame }: WeekChartProps) {
  const hours = useIsMobile() ? 3 : 1;
  const perDay = 24 / hours;
  const cells = weekCells(values, hours);
  const most = Math.max(1, ...cells.map((c) => c.value ?? 0));
  /** What stands behind a cell, unless there is nothing. */
  const behind = (cell: WeekCell | null) =>
    cell?.value && onOpen ? { label: `Show the ${format(cell.value)}`, run: () => onOpen(cell) } : undefined;
  const moments = useChartMoments({ keys: cells.map((c) => `${hours} ${c.name}`), row: perDay, start: 0, onEnter: (i) => behind(cells[i]!)?.run() });
  const { at, read } = moments;
  const chosen = at === null ? null : cells[at]!;
  const shown = read === null ? null : cells[read]!;
  const step = hours > 1 ? "three hours" : "hour";
  const readout = (
    <ChartReadout
      when={shown?.name ?? period}
      readings={[{ value: shown ? say(shown.value, format) : wholeWeek(values, format) }]}
      moments={moments}
      count={cells.length}
      step={step}
      open={behind(chosen)}
    />
  );
  return (
    <ChartFrame title={title} sub={sub} {...frame} height={hours > 1 ? 410 : 240} readout={readout} table={<WeekTable title={title} cells={cells} perDay={perDay} />}>
      <ChartSlider
        title={title}
        says={chosen ? `${chosen.name}: ${say(chosen.value, format)}` : "Nothing chosen"}
        moments={moments}
        count={cells.length}
        step={step}
        wrap
        className="grid grid-cols-[2rem_minmax(0,1fr)] items-center gap-x-1.5 gap-y-0.5"
      >
        {WEEKDAYS.map((day, d) => (
          <Row key={day} day={day} first={d * perDay} cells={cells.slice(d * perDay, (d + 1) * perDay)} at={at} most={most} />
        ))}
        <span />
        <div aria-hidden className="grid grid-cols-4 text-xs text-muted-foreground">
          {[0, 6, 12, 18].map((h) => <span key={h}>{hourName(h)}</span>)}
        </div>
      </ChartSlider>
      <Legend most={most} hours={hours} missing={values.includes(null)} format={format} />
    </ChartFrame>
  );
}
