import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";

const FEW = 4;

/** The first few, and the rest one press away. */
export function Few<T>({ items, limit = FEW, children }: { items: T[]; limit?: number; children: (shown: T[]) => ReactNode }) {
  const [all, setAll] = useState(false);
  return (
    <>
      {children(all ? items : items.slice(0, limit))}
      {items.length > limit && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${items.length}`}</Button>}
    </>
  );
}
