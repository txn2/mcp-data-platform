import { ChevronDown, ChevronRight } from "lucide-react";

import { Button } from "@/components/ui/button";
import { plural, sayCount } from "@/lib/values";
import { PARTS, type Part, type PartId } from "./spans";

/** Which parts of the timeline are folded. The page keeps it, so that it stays while the filters or the day change. */
export interface Folds {
  has: (part: PartId) => boolean;
  turn: (part: PartId) => void;
}

/** The heading of a part, which folds it (#3646). */
export function PartHead({ part: { id, rows, failed }, folds }: { part: Part; folds: Folds }) {
  const folded = folds.has(id);
  const Icon = folded ? ChevronRight : ChevronDown;
  return (
    <h3 className="font-normal">
      <Button type="button" variant="ghost" wrap aria-expanded={!folded} className="h-auto min-h-9.5 justify-start gap-2 px-1 text-left font-normal max-md:min-h-11" onClick={() => folds.turn(id)}>
        <Icon aria-hidden className="size-4 shrink-0" />
        <span className="flex flex-wrap gap-x-2">
          <b className="font-semibold">{PARTS[id]}</b>
          <span className="text-muted-foreground">{plural(rows.length, "schedule")}</span>
          {failed > 0 && <span className="text-destructive">{sayCount(failed)} with failed runs</span>}
        </span>
      </Button>
    </h3>
  );
}
