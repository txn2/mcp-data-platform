import { useState } from "react";
import { CalendarRange, Flag, Pencil } from "lucide-react";

import type { ProjectDate } from "@/api/portal/hooks/projectDates";
import { Button, IconButton } from "@/components/ui/button";
import { inApp } from "@/lib/inApp";
import { sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";
import { LinkTo } from "../parts";
import { toProject, type Navigate } from "../words";
import { isPast, sayDates, sayFar } from "./dateWords";

export const DateIcon = ({ date, className }: { date: Pick<ProjectDate, "last">; className?: string }) => {
  const Icon = date.last ? CalendarRange : Flag;
  return <Icon aria-hidden className={cn("size-4 shrink-0 text-chart-3", className)} />;
};

/** The dates of a project, what comes next first. The ones that are over stand behind a button. */
export function DateList({ project, dates, can, onChange, onNavigate }: { project: string; dates: ProjectDate[]; can: boolean; onChange: (date: ProjectDate) => void; onNavigate: Navigate }) {
  const [all, setAll] = useState(false);
  const over = dates.filter((d) => isPast(d));
  const shown = [...dates.filter((d) => !isPast(d)), ...(all ? [...over].reverse() : [])];
  return (
    <>
      <ul className="grid divide-y border-t">
        {shown.map((d) => (
          <li key={d.id} className="flex items-start gap-2.5 py-2">
            <DateIcon date={d} className="mt-0.5" />
            <div className="min-w-0 flex-1">
              <p className="flex flex-wrap items-baseline gap-x-2"><span className="font-medium wrap-anywhere">{d.name}</span></p>
              <p className="text-muted-foreground">{sayDates(d)} · {sayFar(d)}</p>
              {d.note && <p className="wrap-anywhere text-soft-foreground">{d.note}</p>}
              {d.link && <LinkTo to={inApp(d.link.path)} onNavigate={onNavigate} className="text-link">{d.link.reference} {d.link.title}</LinkTo>}
              {d.project !== project && <p className="text-xs text-muted-foreground">From the project <LinkTo to={toProject(d.project, "/details")} onNavigate={onNavigate} className="inline text-link max-md:min-h-0">{d.project_name}</LinkTo></p>}
            </div>
            {can && d.project === project && <IconButton label={`Change ${d.name}`} onClick={() => onChange(d)}><Pencil aria-hidden /></IconButton>}
          </li>
        ))}
      </ul>
      {over.length > 0 && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setAll(!all)}>{all ? "Hide past dates" : `Show past dates (${sayCount(over.length)})`}</Button>}
    </>
  );
}
