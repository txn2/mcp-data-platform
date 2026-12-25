import { useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { sayCount } from "@/lib/values";

/** The first of several, and a button for the rest. */
export function Few<T>({ items, most = 5, children }: { items: T[]; most?: number; children: (shown: T[]) => ReactNode }) {
  const [all, setAll] = useState(false);
  return (
    <>
      {children(all ? items : items.slice(0, most))}
      {items.length > most && (
        <div>
          <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(items.length)}`}</Button>
        </div>
      )}
    </>
  );
}
