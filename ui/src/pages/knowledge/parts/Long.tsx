import { useEffect, useRef, useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

const FOLDED = 320;

/** A long text starts folded, so that what comes after it stays near. */
export function Long({ children, className }: { children: ReactNode; className?: string }) {
  const [all, setAll] = useState(false);
  const [long, setLong] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const measure = () => setLong(el.scrollHeight > FOLDED * 1.25);
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const watch = new ResizeObserver(measure);
    for (const child of el.children) watch.observe(child);
    return () => watch.disconnect();
  }, []);
  const folded = long && !all;
  return (
    <div className={cn("grid grid-cols-[minmax(0,1fr)] gap-1", className)}>
      <div ref={box} className={folded ? "max-h-80 overflow-hidden mask-b-from-70%" : undefined} inert={folded}>{children}</div>
      {long && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all of it"}</Button>}
    </div>
  );
}
