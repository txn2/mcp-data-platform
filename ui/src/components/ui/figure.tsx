import * as React from "react";
import { ArrowDown, ArrowUp, TriangleAlert } from "lucide-react";

import { compare, formatCount, type Change, type Compared, type Measured } from "@/lib/chart";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { toneColor, type ChartTone } from "./chart";
import { Skeleton } from "./skeleton";

const box = "grid min-w-0 content-start gap-0.5 rounded-lg border bg-card px-3.5 py-3";

/** The most figures in a line, by how many there are, so that two lines hold as many each. The width of
 * a card is at least the share it would have in such a line, less a pixel for rounding. */
const IN_LINE = {
  4: "md:grid-cols-[repeat(auto-fit,minmax(max(10rem,calc((100%-2.25rem)/4-1px)),1fr))]",
  3: "md:grid-cols-[repeat(auto-fit,minmax(max(10rem,calc((100%-1.5rem)/3-1px)),1fr))]",
};

/** Up to four figures beside each other, two on a phone. More of them stand in even lines. */
export function Figures({ children, className }: { children: React.ReactNode; className?: string }) {
  const count = React.Children.toArray(children).length;
  return <div className={cn("grid grid-cols-2 gap-3", IN_LINE[count === 5 || count === 6 ? 3 : 4], className)}>{children}</div>;
}

function Difference({ change }: { change: Change }) {
  const Arrow = change.direction === "up" ? ArrowUp : ArrowDown;
  if (!change.direction) return <p className="text-xs text-muted-foreground">{change.text}</p>;
  return (
    <p className={cn("flex items-center gap-1", change.tone === "ok" && "text-ok", change.tone === "bad" && "text-destructive")}>
      <Arrow className="size-3.25 shrink-0" aria-hidden />
      <span className="min-w-0">{change.text}</span>
    </p>
  );
}

export interface FigureCardProps {
  /** What is counted. Its unit is in the number or in this name. */
  label: string;
  /** The number as it is written, or null when there is none. */
  shown: string | null;
  /** A second line: "0.1% of all". */
  of?: React.ReactNode;
  change?: Change;
  /** In place of the number when there is none, and why. */
  none?: string;
  why?: string;
  loading?: boolean;
  failed?: boolean;
  onRetry?: () => void;
  /** Goes to what is counted, one by one. */
  onOpen?: () => void;
}

function Shown({ shown, onOpen, label }: Pick<FigureCardProps, "shown" | "onOpen" | "label">) {
  const look = "text-2xl font-semibold break-words";
  if (!onOpen) return <p className={look}>{shown}</p>;
  return (
    <button
      type="button"
      role="link"
      aria-label={`${shown}, show ${label}`}
      data-figure-focus
      className={cn(look, "min-h-control max-w-full max-md:min-w-11! cursor-pointer justify-self-start rounded-md text-left outline-none hover:text-link max-md:-my-2 focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring md:min-h-0")}
      onClick={onOpen}
    >
      {shown}
    </button>
  );
}

/** A figure whose number is already written. A page that has the numbers uses
 * Figure, which also says how they compare. */
export function FigureCard({ label, shown, of, change, none = "Not measured", why, loading, failed, onRetry, onOpen }: FigureCardProps) {
  const card = React.useRef<HTMLDivElement>(null);
  const asked = React.useRef(false);
  React.useEffect(() => {
    if (loading || !asked.current) return;
    asked.current = false;
    if (document.activeElement === card.current) card.current?.querySelector<HTMLElement>("[data-figure-focus]")?.focus();
  }, [loading]);
  const retry = () => {
    asked.current = true;
    card.current?.focus();
    onRetry?.();
  };

  let body = (
    <>
      <Shown shown={shown} onOpen={onOpen} label={label} />
      {of && <div className="text-xs text-muted-foreground">{of}</div>}
      {change && <Difference change={change} />}
    </>
  );
  if (loading) {
    body = (
      <div role="status">
        <span className="sr-only">Loading {label}</span>
        <Skeleton className="mt-1 mb-2 h-6 w-3/5 motion-reduce:animate-none" />
        <Skeleton className="h-3 w-4/5 motion-reduce:animate-none" />
      </div>
    );
  } else if (failed) {
    body = (
      <>
        <p role="alert" className="text-lg font-medium">Could not be loaded</p>
        {onRetry && <Button variant="link" data-figure-focus className="justify-self-start px-0" aria-label={`Try again: ${label}`} onClick={retry}>Try again</Button>}
      </>
    );
  } else if (shown === null) {
    body = (
      <>
        <p className="text-lg font-medium">{none}</p>
        {why && <p className="text-xs text-muted-foreground">{why}</p>}
      </>
    );
  }
  return (
    <div ref={card} tabIndex={-1} role="group" aria-label={label} data-slot="figure" className={cn(box, "outline-none")}>
      <h3 className="font-medium text-soft-foreground">{label}</h3>
      {body}
    </div>
  );
}

export interface FigureProps extends Omit<FigureCardProps, "shown" | "change">, Partial<Pick<Compared, "good" | "words" | "format">> {
  /** null: nothing was measured, or there was nothing to measure. */
  value: Measured;
  /** The same number for the time before. null: there is nothing earlier. Left out:
   * this figure is not compared, such as how many are running now. */
  before?: Measured;
  /** Some days are missing, so nothing is compared. The time range says which. */
  incomplete?: boolean;
}

/** One number people ask for, and how it differs from the time before. */
export function Figure({ value, before, incomplete, good, words, format = formatCount, ...card }: FigureProps) {
  let change: Change | undefined;
  if (value !== null && before !== undefined) {
    change = incomplete ? { text: "Not compared" } : compare({ value, before, good, words, format });
  }
  return <FigureCard {...card} shown={value === null ? null : format(value)} change={change} />;
}

/** From where on a limit is worth a warning, and where it is nearly reached. */
const WARN = 80;
const FULL = 95;

function fullness(percent: number): ChartTone {
  if (percent >= FULL) return "error";
  return percent >= WARN ? "warn" : 1;
}

/** How much of something is used, as a bar. Words beside it say the same. */
export function Meter({ label, percent, tone, says, children }: { label: string; percent: number; tone: ChartTone; says?: string; children?: React.ReactNode }) {
  return (
    <div role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.min(100, Math.round(percent))} aria-valuetext={says} className="relative h-3 overflow-hidden rounded-md bg-muted">
      <i className="block h-full" style={{ width: `${Math.min(100, Math.max(percent ? 1 : 0, percent))}%`, background: toneColor(tone) }} />
      {children}
    </div>
  );
}

export interface CapacityProps {
  title: string;
  used: number;
  /** null: there is none. */
  limit: number | null;
  format?: (n: number) => string;
  /** What happens at the limit: "New files are refused." */
  over: string;
  /** Who is told, and when: "Administrators are told at 80%." */
  told?: string;
  /** What to say when there is no limit. */
  unlimited?: string;
  /** When it will be full, as it grows now. */
  outlook?: React.ReactNode;
}

/** How full something with a limit is. The words say it; the bar helps. */
export function Capacity({ title, used, limit, format = formatBytes, over, told, unlimited = "There is no limit. An administrator can set one.", outlook }: CapacityProps) {
  const percent = limit ? (used / limit) * 100 : null;
  const says = (p: number) => {
    if (p > 100) return `Over the limit. ${over}`;
    return `${p > 0 && p < 1 ? "Under 1" : Math.floor(p)}% is used.`;
  };
  return (
    <section aria-label={title} data-slot="capacity" className={cn(box, "gap-2")}>
      <h3 className="text-base font-semibold break-words">{title}</h3>
      <p className="text-2xl font-semibold">
        {format(used)}
        {limit !== null && <span className="text-sm font-normal text-muted-foreground"> of {format(limit)}</span>}
      </p>
      {percent === null ? (
        <p className="text-xs text-muted-foreground">{unlimited}</p>
      ) : (
        <>
          <Meter label={title} percent={percent} tone={fullness(percent)} says={says(percent)}>
            <i className="absolute inset-y-0 w-0.5 bg-foreground" style={{ left: `${WARN}%` }} />
          </Meter>
          <p>
            {percent >= WARN && <TriangleAlert className="mr-1 inline size-3.5 align-[-0.125em]" aria-hidden />}
            {says(percent)} {told && <span className="text-xs text-muted-foreground">{told}</span>}
          </p>
          {outlook && <p>{outlook}</p>}
        </>
      )}
    </section>
  );
}
