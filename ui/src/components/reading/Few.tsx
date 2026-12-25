import { useState, type Key, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { sayCount } from "@/lib/values";

/** The first few of a list, and all of it on asking. */
export function Few<T>({ of, most = 5, keyOf, children, label }: { of: T[]; most?: number; keyOf: (item: T) => Key; children: (item: T) => ReactNode; label?: string }) {
  const [all, setAll] = useState(false);
  return (
    <>
      <ul aria-label={label} className="divide-y">{(all ? of : of.slice(0, most)).map((item) => <li key={keyOf(item)}>{children(item)}</li>)}</ul>
      {of.length > most && <Button type="button" variant="link" className="justify-self-start px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(of.length)}`}</Button>}
    </>
  );
}
