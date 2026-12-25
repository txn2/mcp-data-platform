import * as React from "react";
import { ChevronDown, ChevronRight } from "lucide-react";

import type { NumbersQuery } from "@/api/admin/hooks/dashboard";
import { Button } from "@/components/ui/button";
import { ChartFrame } from "@/components/ui/chart";
import { Figure, FigureCard, Figures, type FigureProps } from "@/components/ui/figure";
import { LoadingRows, NotLoaded, Note } from "@/components/ui/say";
import { useIsMobile } from "@/hooks/useIsMobile";
import { formatCount } from "@/lib/chart";
import { sayHour } from "@/lib/values";

/** The shape of a tab's numbers while they are read, so that nothing moves when they come. */
export interface Shape {
  figures: string[];
  /** The charts, beside each other. */
  rows: { titles: string[]; height: number }[];
}

export const TWO = "grid grid-cols-[minmax(0,1fr)] gap-3 lg:grid-cols-2";
export const THREE = "grid grid-cols-[minmax(0,1fr)] gap-3 lg:grid-cols-3";

function Coming({ shape }: { shape: Shape }) {
  return (
    <>
      <Figures>{shape.figures.map((label) => <FigureCard key={label} label={label} shown={null} loading />)}</Figures>
      {shape.rows.map(({ titles, height }) => (
        <div key={titles.join()} className={titles.length === 3 ? THREE : titles.length === 2 ? TWO : undefined}>
          {titles.map((title) => <ChartFrame key={title} title={title} height={height} loading>{null}</ChartFrame>)}
        </div>
      ))}
    </>
  );
}

const clock = (at: number) => sayHour(new Date(at));

/** The numbers of a tab, which come together: their shape first, and what is still true when they do not come. */
export function Numbers<T>({ read, what, shape, still, children }: {
  read: NumbersQuery<T>;
  /** "The numbers of the calls" */
  what: string;
  shape: Shape;
  still?: React.ReactNode;
  children: (data: T) => React.ReactNode;
}) {
  const { data, isError, refetch, dataUpdatedAt } = read;
  if (data === undefined) return isError ? <NotLoaded what={what} still={still} onRetry={() => void refetch()} /> : <Coming shape={shape} />;
  return (
    <>
      {isError && <Note tone="warn">The numbers could not be read again. These are from {clock(dataUpdatedAt)}.</Note>}
      {children(data)}
    </>
  );
}

/** A figure counted in whole numbers that leads to what it counts. */
export function Counted({ value, before, ...figure }: Omit<FigureProps, "value" | "before"> & { value: number; before?: number | null }) {
  return <Figure format={formatCount} {...figure} value={value} before={before} onOpen={value > 0 ? figure.onOpen : undefined} />;
}

/** One part of a tab that is a list, with its own way to say that it comes or does not. */
export function Part({ title, sub, loading, failed, onRetry, children }: {
  title: string;
  sub?: React.ReactNode;
  loading?: boolean;
  failed?: boolean;
  onRetry?: () => void;
  children: React.ReactNode;
}) {
  return (
    <ChartFrame title={title} sub={sub} failed={failed} onRetry={onRetry} height={220}>
      {loading ? <div role="status"><span className="sr-only">Loading {title}</span><LoadingRows rows={4} /></div> : children}
    </ChartFrame>
  );
}

/** A later part of a long tab. On a phone it is closed at first, and what is in it is read when it opens. */
export function Section({ title, asked = 0, children }: { title: string; /** Counts how often something on the page led here: it opens then. */ asked?: number; children: React.ReactNode }) {
  const phone = useIsMobile();
  const [opened, setOpened] = React.useState(false);
  React.useEffect(() => { if (asked > 0) setOpened(true); }, [asked]);
  const open = !phone || opened;
  const Sign = open ? ChevronDown : ChevronRight;
  return (
    <section aria-label={title} className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <h2 className="text-base font-semibold">
        {phone ? <Button type="button" variant="outline" className="w-full justify-start" aria-expanded={open} onClick={() => setOpened(!opened)}><Sign aria-hidden />{title}</Button> : title}
      </h2>
      {open && children}
    </section>
  );
}
