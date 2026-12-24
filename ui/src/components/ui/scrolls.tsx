import { useRef, type ReactNode } from "react";

import { useScrollStop } from "@/hooks/useScrollStop";
import { cn } from "@/lib/utils";

/** A box that scrolls when what it holds is long, by keyboard too. */
export function Scrolls({ label, className, children }: { label: string; className?: string; children: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  useScrollStop(box, label);
  return (
    <div ref={box} className={cn("overflow-y-auto outline-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring", className)}>
      {children}
    </div>
  );
}
