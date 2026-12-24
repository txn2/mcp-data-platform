import * as React from "react";

import { checkFrom, checkTo, dayAfter, RANGES, sayBefore, sayRange, type RangeKey, type TimeRange } from "@/lib/chartTime";
import { homeZone, wallTime } from "@/lib/fieldTime";
import { Button } from "./button";
import { DateField } from "./date-field";
import { Form } from "./form";

/** The day it is for the reader, as YYYY-MM-DD. */
const localToday = () => wallTime(new Date(), homeZone()).slice(0, 10);

export interface TimeRangeProps {
  /** The times on offer. Own dates are always there, unless `longest` is 0. */
  ranges: readonly RangeKey[];
  value: TimeRange;
  onChange: (value: TimeRange) => void;
  /** What the page's figures are compared with. Left out: the same time before.
   * Say here when days are missing, so that nothing is compared. */
  compared?: React.ReactNode;
  /** The most days of one's own that can be shown at once. */
  longest?: number;
  /** How many days back there is anything to show. */
  keeps?: number;
  today?: string;
}

const choice =
  "flex h-control min-w-11 cursor-pointer items-center justify-center border-l border-l-border bg-card px-3 outline-none first:border-l-0 hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring aria-pressed:bg-selected aria-pressed:font-medium aria-pressed:text-link";

function OwnDates({ start, limits, onDone, onCancel }: {
  start: { from: string; to: string };
  limits: { today: string; longest: number; keeps?: number };
  onDone: (dates: { from: string; to: string }) => void;
  onCancel: () => void;
}) {
  const [from, setFrom] = React.useState(start.from);
  const [to, setTo] = React.useState(start.to);
  const form = React.useRef<HTMLDivElement>(null);
  React.useEffect(() => form.current?.querySelector("input")?.focus(), []);
  return (
    <div
      ref={form}
      onKeyDown={(e) => {
        if (e.key !== "Escape") return;
        e.stopPropagation();
        onCancel();
      }}
    >
      <Form aria-label="Own dates" className="flex flex-wrap items-start gap-3" onSubmit={() => onDone({ from, to })}>
        <DateField label="From" required className="w-40 max-md:flex-1" value={from} onChange={setFrom} check={(v) => checkFrom(v, limits)} />
        <DateField label="To" required className="w-40 max-md:flex-1" value={to} onChange={setTo} check={(v) => checkTo(from, v, limits)} />
        {/* In line with the boxes, which stand under their names. */}
        <div className="flex gap-2 max-md:basis-full md:pt-6">
          <Button type="submit">Show these days</Button>
          <Button type="button" variant="ghost" onClick={onCancel}>Cancel</Button>
        </div>
      </Form>
    </div>
  );
}

/**
 * The time that all figures and charts of a page are about, once, above them,
 * with what they are compared with.
 */
export function TimeRangeControl({ ranges, value, onChange, compared, longest = 90, keeps, today = localToday() }: TimeRangeProps) {
  const [asking, setAsking] = React.useState(false);
  const group = React.useRef<HTMLDivElement>(null);
  const pressed = asking ? "own" : value.key;
  const close = (key: string) => {
    setAsking(false);
    // The box that had the cursor is gone.
    group.current?.querySelector<HTMLElement>(`[data-range="${key}"]`)?.focus();
  };
  const start = value.key === "own" ? value : { from: dayAfter(today, -13), to: today };
  return (
    <div data-slot="time-range" className="grid gap-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <div ref={group} role="group" aria-label="Time" className="flex max-w-full flex-wrap overflow-hidden rounded-md border border-input">
          {ranges.map((k) => (
            <button key={k} type="button" data-range={k} aria-pressed={pressed === k} className={choice} onClick={() => { setAsking(false); if (value.key !== k) onChange({ key: k }); }}>
              <span className="max-md:hidden">{RANGES[k].label}</span>
              <span className="md:hidden">{RANGES[k].short}</span>
            </button>
          ))}
          {longest > 0 && (
            <button type="button" data-range="own" aria-pressed={pressed === "own"} className={choice} onClick={() => setAsking(true)}>
              Own<span className="max-md:sr-only">&nbsp;dates</span>
            </button>
          )}
        </div>
        {!asking && (
          <span className="text-xs text-muted-foreground">
            {value.key === "own" && `${sayRange(value, today)}. `}
            {compared ?? sayBefore(value)}
          </span>
        )}
      </div>
      {asking && (
        <OwnDates
          start={start}
          limits={{ today, longest, keeps }}
          onCancel={() => close(value.key)}
          onDone={(dates) => { onChange({ key: "own", ...dates }); close("own"); }}
        />
      )}
    </div>
  );
}
