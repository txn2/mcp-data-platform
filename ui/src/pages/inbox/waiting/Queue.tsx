import { useId, useState, type ReactNode } from "react";
import { ChevronRight } from "lucide-react";

import { Button } from "@/components/ui/button";
import { sayCount } from "@/lib/values";
import { queueTitle } from "@/lib/waiting";

/**
 * What waits on nobody in particular (#3600): anyone of the group may answer
 * it, so no badge counts it and it opens only when asked for, or when a link
 * leads to one of its rows.
 */
export function Queue({ name, total, open, more, children }: { name: string; total: number; open: boolean; more: ReactNode; children: ReactNode }) {
  const [chosen, setChosen] = useState<boolean>();
  const list = useId();
  const shown = chosen ?? open;
  const title = queueTitle(name);
  return (
    <section aria-label={title} className="grid grid-cols-[minmax(0,1fr)] gap-2.5">
      <Button type="button" variant="ghost" aria-expanded={shown} aria-controls={list} onClick={() => setChosen(!shown)} className="justify-self-start gap-1.5 px-1.5 font-semibold">
        <ChevronRight aria-hidden className={`transition-transform motion-reduce:transition-none ${shown ? "rotate-90" : ""}`} />
        {title}{total > 0 && <span className="font-normal text-muted-foreground">{sayCount(total)}</span>}
      </Button>
      <div id={list} hidden={!shown} className="grid grid-cols-[minmax(0,1fr)] gap-2.5 [&[hidden]]:hidden">
        <ul aria-label={title} className="grid grid-cols-[minmax(0,1fr)] gap-2.5">{children}</ul>
        {more}
      </div>
    </section>
  );
}
