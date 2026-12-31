import { useState } from "react";
import { Lock } from "lucide-react";

import { useLogs, useProjectLogs, useTurnLog, type ProjectLog } from "@/api/portal/hooks/logs";
import { refusalText } from "@/components/attributes/attributeFormat";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { SwitchField } from "@/components/ui/choice-field";
import { NotLoaded } from "@/components/ui/say";
import { toast } from "@/lib/toast";
import { PartCard } from "../parts";
import type { PartProps } from "../words";
import { sayClosedDays } from "../logs/closedWords";
import { CloseSheet } from "./CloseSheet";

/** Which logs the project uses (#3712). A deployment without logs has no such card. */
export function LogsCard({ project, may }: PartProps) {
  // One that is on in no project is in no other answer, so a Lead's page asks for itself.
  const any = useLogs().length > 0 || may.lead;
  const { data = [], isError, refetch } = useProjectLogs(project.id, any);
  if (isError && data.length === 0) return <NotLoaded small what="The logbooks of this project" onRetry={() => void refetch()} />;
  if (data.length === 0) return null;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <PartCard title="Logbooks">
        <ul className="grid divide-y border-t">{data.map((l) => <Row key={l.log} of={l} project={project.id} may={may.lead} />)}</ul>
      </PartCard>
      {may.lead && <p className="text-xs text-muted-foreground">Sub-projects follow these settings unless they change them. Turning a logbook off stops new entries. What was recorded stays and is counted.</p>}
    </div>
  );
}

function Row({ of: l, project, may }: { of: ProjectLog; project: string; may: boolean }) {
  const turn = useTurnLog(project);
  const send = (on: boolean) => turn.mutate({ log: l.log, on }, { onSuccess: () => toast({ text: `${l.label} is ${on ? "on" : "off"} for this project` }) });
  if (may && !l.every_project) {
    return (
      <li className="grid gap-1 py-2">
        <SwitchField label={l.label} help={l.description} value={turn.isPending ? turn.variables.on : l.is_on} busy={turn.isPending} error={turn.isError ? refusalText(turn.error, "Try again.") : undefined} onChange={send} />
        <Closed of={l} project={project} may />
      </li>
    );
  }
  return (
    <li className="grid gap-1 py-2">
      <div className="flex items-center gap-3">
        <div className="min-w-0 flex-1"><span className="font-semibold">{l.label}</span>{l.description && <div className="text-xs text-muted-foreground">{l.description}</div>}</div>
        {l.every_project ? <Badge variant="outline">All projects</Badge> : <span className="text-muted-foreground">{l.is_on ? "On" : "Off"}</span>}
      </div>
      <Closed of={l} project={project} may={may} />
    </li>
  );
}

/** Up to which day it is closed, and for a Lead the way to change that (#3737). */
function Closed({ of: l, project, may }: { of: ProjectLog; project: string; may: boolean }) {
  const [asking, setAsking] = useState(false);
  if (!l.closed && !may) return null;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
      {l.closed && <span className="inline-flex items-center gap-1.5"><Lock aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />{sayClosedDays(l.closed)}</span>}
      {may && <Button type="button" variant="link" size="text" aria-label={`${l.closed ? "Change the closed days" : "Close days"} of ${l.label}`} onClick={() => setAsking(true)}>{l.closed ? "Change…" : "Close days…"}</Button>}
      {asking && <CloseSheet of={l} project={project} onClose={() => setAsking(false)} />}
    </div>
  );
}
