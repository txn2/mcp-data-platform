import { useState } from "react";

import type { ToolPage } from "@/api/admin/hooks/tools";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { sayCount, sayHour } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { withCount } from "@/pages/connections/parts";
import { callsPath } from "@/pages/dashboard/address";
import { EndMark, sayRun } from "./Answer";
import type { Run, Trying } from "./useTrying";
import { sayValues } from "./words";

const FIRST = 8;

function Line({ run, tool, on, onShow, onUse }: { run: Run; tool: ToolPage; on: boolean; onShow: () => void; onUse: () => void }) {
  const at = sayHour(new Date(run.at));
  return (
    <li className={cn("flex items-start gap-2 border-t px-1 py-2 first:border-t-0", on && "bg-selected")}>
      <Button type="button" variant="ghost" aria-pressed={on} onClick={onShow} className="h-auto min-w-0 flex-1 flex-col items-start gap-0.5 px-1 py-1 text-left font-normal whitespace-normal">
        <span className="line-clamp-2 wrap-anywhere">{sayValues(run.values)}</span>
        <span className="flex flex-wrap items-center gap-x-2"><EndMark end={run.end} /><span className="text-muted-foreground">{[sayRun(run, tool, true), at].filter(Boolean).join(" · ")}</span></span>
      </Button>
      <Button type="button" variant="link" className="shrink-0 px-1" aria-label={`Use these values, from the run at ${at}`} onClick={onUse}>Use these values</Button>
    </li>
  );
}

/** The runs since the tool was opened, to compare one with another. */
export function Runs({ tool, trying, go }: { tool: ToolPage; trying: Trying; go: (path: string) => void }) {
  const { runs, shown } = trying;
  const [all, setAll] = useState(false);
  if (runs.length === 0) return null;
  return (
    <SectionCard title={withCount("Runs of this visit", runs.length)} action={<Button type="button" variant="link" className="px-1" onClick={trying.clearRuns}>Clear the list</Button>}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
        <ul aria-label="Runs">{(all ? runs : runs.slice(0, FIRST)).map((r) => <Line key={r.id} run={r} tool={tool} on={r === shown} onShow={() => trying.show(r.id)} onUse={() => trying.fill(r.values, r.persona, "The values of that run are filled in")} />)}</ul>
        {runs.length > FIRST && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(runs.length)}`}</Button>}
        <p className="text-muted-foreground">This list is gone when you leave the tool.{tool.counted && <> <InnerLink inText to={callsPath("24h", { tool: tool.name })} go={go}>Events keeps every call</InnerLink></>}</p>
      </div>
    </SectionCard>
  );
}
