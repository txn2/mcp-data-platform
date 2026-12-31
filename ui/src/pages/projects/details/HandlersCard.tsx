import { TriangleAlert, Zap } from "lucide-react";

import { useProjectHandlers, type ProjectHandler } from "@/api/portal/hooks/projectHandlers";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { sayEvents, sayOnlyWhen } from "@/pages/automations/ofHandlers/projectEvents";
import { LinkTo, PartCard } from "../parts";
import type { PartProps } from "../words";

/** The automations that something in this project starts, with their last run (#3740). */
export function HandlersCard({ project, onNavigate }: PartProps) {
  const { data, isError, refetch } = useProjectHandlers(project.id);
  if (!data) return isError ? <NotLoaded small what="The automations of this project" onRetry={() => void refetch()} /> : <PartCard title="Automations"><LoadingRows rows={2} /></PartCard>;
  return (
    <PartCard title="Automations" count={data.length || undefined}>
      {data.length === 0
        ? <p className="text-muted-foreground">Nothing in this project starts an automation. A Lead adds a project event on the page of an automation, under What starts it.</p>
        : <ul className="divide-y">{data.map((h) => <Line key={h.handler} of={h} onNavigate={onNavigate} />)}</ul>}
    </PartCard>
  );
}

function Line({ of: h, onNavigate }: { of: ProjectHandler } & Pick<PartProps, "onNavigate">) {
  const { automation: a } = h;
  const only = sayOnlyWhen(h);
  return (
    <li className="grid gap-0.5 py-2">
      <div className="flex items-center gap-2.5">
        <Zap aria-hidden className={cn("size-4 shrink-0 text-muted-foreground", !h.enabled && "opacity-60")} />
        {a.can_open ? <LinkTo to={`/automations/${encodeURIComponent(a.id)}?open=${encodeURIComponent(h.handler)}`} onNavigate={onNavigate} className="font-medium text-link wrap-anywhere">{a.name}</LinkTo> : <span className="font-medium wrap-anywhere">{a.name}</span>}
      </div>
      <div className="grid gap-0.5 pl-6.5">
        <span className="wrap-anywhere">{sayEvents(h.events)}{only && `, only when ${only}`}</span>
        <span className="text-xs text-muted-foreground">{[`Owned by ${h.owner.name || h.owner.email}`, h.sub_projects && "Also in sub-projects", plural(h.runs, "run")].filter(Boolean).join(" · ")}</span>
        <Last of={h} />
        <NotRun of={h} />
      </div>
    </li>
  );
}

const ALERT = "text-destructive wrap-anywhere";
const SIGN = <TriangleAlert aria-hidden className="mr-1.5 inline size-4 align-text-bottom" />;

function Last({ of: { enabled, stopped, last } }: { of: ProjectHandler }) {
  if (stopped) return <span className={ALERT}>{SIGN}Stopped. {stopped}</span>;
  if (!enabled) return <span className="text-xs text-muted-foreground">Turned off</span>;
  if (!last) return <span className="text-xs text-muted-foreground">Has not run yet</span>;
  if (last.status === "failed") return <span className={ALERT}>{SIGN}Failed <When at={last.at} />. {last.error}</span>;
  return <span className="text-xs text-muted-foreground">{last.status === "running" ? "Running since" : "Last run"} <When at={last.at} /></span>;
}

/** What happened and started no run, while the automation is on. */
function NotRun({ of: { enabled, stopped, not_run: missed } }: { of: ProjectHandler }) {
  if (!missed || !enabled || stopped) return null;
  return <span className={ALERT}>{SIGN}{plural(missed.count, "event")} did not start it, the last one <When at={missed.at} />: {missed.reason}.</span>;
}
