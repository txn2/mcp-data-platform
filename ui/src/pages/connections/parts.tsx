import { Fragment, useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { sayCount } from "@/lib/values";

// Small parts that the cards of a connection share.

/** The cards of a part, with the smaller ones at the side where there is room, and below where there is not. */
export function Beside({ side, children }: { side: ReactNode; children: ReactNode }) {
  const cards = "grid grid-cols-[minmax(0,1fr)] content-start gap-3.5";
  return (
    <div className="@container">
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3.5 @4xl:grid-cols-[minmax(0,2fr)_minmax(17.5rem,1fr)]">
        <div className={cards}>{children}</div>
        <div className={cards}>{side}</div>
      </div>
    </div>
  );
}

interface Asked<T> {
  data?: T;
  isError: boolean;
  refetch: () => unknown;
}

/** What a card shows once its own request is answered. Until then, or when it failed, the card says so and the page goes on. */
export function Loaded<T>({ from, what, children }: { from: Asked<T>; what: string; children: (data: T) => ReactNode }) {
  if (from.data !== undefined) return <>{children(from.data)}</>;
  return from.isError ? <NotLoaded small what={what} onRetry={() => void from.refetch()} /> : <Loading />;
}

/** The first few of a list, and the way to all of them. */
export function Few<T>({ items, few, label, idOf, children }: { items: T[]; few: number; label?: string; idOf: (item: T) => string; children: (item: T) => ReactNode }) {
  const [all, setAll] = useState(false);
  if (items.length === 0) return null;
  return (
    <div>
      <ul aria-label={label}>{(all ? items : items.slice(0, few)).map((item) => <Fragment key={idOf(item)}>{children(item)}</Fragment>)}</ul>
      {items.length > few && <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(items.length)}`}</Button>}
    </div>
  );
}

/** A card's title with how many there are. */
export const withCount = (title: string, count = 0) => <>{title}{count > 0 && <span className="ml-1.5 font-normal text-muted-foreground">{sayCount(count)}</span>}</>;
