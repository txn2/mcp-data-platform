import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";

/** The first few of many, with the rest one press away. `step` is how many come at a time, or all of them. */
export function Shortened<T>({ items, first, step, children }: { items: T[]; first: number; step?: number; children: (shown: T[]) => ReactNode }) {
  const [limit, setLimit] = useState(first);
  const left = items.length - limit;
  return (
    <>
      {children(items.slice(0, limit))}
      {left > 0 && <div><Button type="button" variant={step ? "outline" : "link"} className={step ? "" : "-ml-1 px-1"} onClick={() => setLimit(step ? limit + step : items.length)}>{step ? `Show ${Math.min(step, left)} more` : `Show all ${items.length}`}</Button></div>}
    </>
  );
}
