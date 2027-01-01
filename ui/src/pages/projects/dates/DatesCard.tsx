import { useState } from "react";
import { Plus } from "lucide-react";

import { useProjectDates, type ProjectDate } from "@/api/portal/hooks/projectDates";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { PartCard } from "../parts";
import type { PartProps } from "../words";
import { DateList } from "./DateList";
import { DateSheet } from "./DateSheet";

/** The days and ranges that the work of a project is planned around, in its Details (#3592). */
export function DatesCard({ project, onNavigate }: PartProps) {
  const { data, isError, refetch } = useProjectDates(project.id);
  const [open, setOpen] = useState<ProjectDate | "new" | null>(null);
  if (!data) return isError ? <NotLoaded small what="The dates of this project" onRetry={() => void refetch()} /> : <Card className="px-3.5 py-3"><LoadingRows rows={2} /></Card>;
  const { dates, can_write: can } = data;
  return (
    <PartCard title="Dates" count={dates.length || undefined} side={can && <Button type="button" variant="outline" onClick={() => setOpen("new")}><Plus aria-hidden />New date</Button>}>
      {dates.length === 0
        ? <p className="text-muted-foreground">{can ? "No dates. Add the days your work is planned around, such as a launch, an audit or a holiday. They are shown on the Timeline." : "No dates. Dates that the team adds are shown here."}</p>
        : <DateList project={project.id} dates={dates} can={can} onChange={setOpen} onNavigate={onNavigate} />}
      {open && <DateSheet project={project.id} date={open === "new" ? undefined : open} onClose={() => setOpen(null)} />}
    </PartCard>
  );
}
