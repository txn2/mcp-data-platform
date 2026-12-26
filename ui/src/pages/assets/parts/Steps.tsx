import { useEffect, useRef } from "react";
import { ChevronLeft, ChevronRight } from "lucide-react";

import { Button, IconButton } from "@/components/ui/button";
import type { Neighbors } from "@/components/ui/list-sheet";
import { useIsMobile } from "@/hooks/useIsMobile";
import { sayCount } from "@/lib/values";

const INSIDE = "[data-slot=sheet-body], input, textarea, [role=menu], [role=alertdialog]";

/** Where an arrow key goes, or 0 when it is pressed for something else. */
function stepBy(e: KeyboardEvent): -1 | 0 | 1 {
  if (e.repeat || e.metaKey || e.ctrlKey || e.altKey) return 0;
  if (e.target instanceof HTMLElement && e.target.closest(INSIDE)) return 0;
  if (e.key === "ArrowLeft") return -1;
  return e.key === "ArrowRight" ? 1 : 0;
}

/** The arrow keys go on to the next asset, unless they move something in the document. */
function useArrows(steps: Neighbors) {
  const latest = useRef(steps);
  useEffect(() => { latest.current = steps; });
  useEffect(() => {
    const press = (e: KeyboardEvent) => {
      const by = stepBy(e);
      const now = latest.current;
      if (by === 0 || now.at + by < 0 || now.at + by >= now.total) return;
      e.preventDefault();
      now.onStep(by);
    };
    document.addEventListener("keydown", press);
    return () => document.removeEventListener("keydown", press);
  }, []);
}

/** Previous and Next in the foot of a preview, with the arrow keys for the same. */
export function Steps({ steps }: { steps: Neighbors }) {
  const phone = useIsMobile();
  useArrows(steps);
  const step = (by: -1 | 1, label: string, reason: string | false) => {
    const Icon = by === 1 ? ChevronRight : ChevronLeft;
    if (phone) return <IconButton variant="outline" label={label} reason={reason} className="flex-none!" onClick={() => steps.onStep(by)}><Icon aria-hidden /></IconButton>;
    return <Button type="button" variant="outline" reason={reason} onClick={() => steps.onStep(by)}>{by === -1 && <Icon aria-hidden />}{label}{by === 1 && <Icon aria-hidden />}</Button>;
  };
  return (
    <>
      {step(-1, "Previous", steps.at === 0 && "This is the first one.")}
      <span role="status" className="flex-none! self-center text-muted-foreground">{sayCount(steps.at + 1)} of {sayCount(steps.total)}</span>
      {step(1, "Next", steps.at === steps.total - 1 && "This is the last one.")}
    </>
  );
}
