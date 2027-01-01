import { useState } from "react";
import { Plus } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";

import { PROJECTS } from "@/api/portal/hooks/projectHeader";
import { useProjectAbout } from "@/api/portal/hooks/projectItems";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { DatesCard } from "../dates/DatesCard";
import { NewProjectSheet } from "../list/NewProjectSheet";
import { ArchivedTag, LinkTo, PartCard } from "../parts";
import { takesSubProject, TOO_DEEP, toProject, type PartProps } from "../words";
import { AboutCard } from "./AboutCard";
import { EndCard } from "./EndCard";
import { HandlersCard } from "./HandlersCard";
import { LogsCard } from "./LogsCard";
import { PlaceCard } from "./PlaceCard";
import { RelatedCard } from "./RelatedCard";
import { WorkAttributesCard } from "./WorkAttributesCard";

/** What the project is called, its attributes, where it belongs, and how it ends (#3328). */
export function DetailsPage(props: PartProps) {
  const { project, may, onNavigate } = props;
  const about = useProjectAbout(project.id);
  if (!about.data) return about.isError ? <NotLoaded what="The details" onRetry={() => void about.refetch()} /> : <Card className="px-3.5 py-3"><LoadingRows rows={7} /></Card>;
  return (
    <div className="@container">
      <div className="flex flex-col gap-3 @4xl:flex-row @4xl:items-start">
        <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] gap-3">
          <AboutCard {...props} about={about.data} />
          <AttributesCard kind="project" id={project.id} onNavigate={onNavigate} onSeeChanges={() => onNavigate(`${toProject(project.id, "/timeline")}?view=log&range=all&what=project:attr`)} />
          <DatesCard {...props} />
          <WorkAttributesCard {...props} />
          <LogsCard {...props} />
          <HandlersCard {...props} />
        </div>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3 @4xl:w-72 @4xl:shrink-0">
          <PlaceCard {...props} />
          <SubProjectsCard {...props} />
          <RelatedCard {...props} about={about.data} />
          {may.lead && <EndCard {...props} />}
        </div>
      </div>
    </div>
  );
}

const FEW = 8;

function SubProjectsCard({ project, may, onNavigate }: PartProps) {
  const [all, setAll] = useState(false);
  const [making, setMaking] = useState(false);
  const qc = useQueryClient();
  const subs = project.sub_projects;
  const fits = takesSubProject(project);
  return (
    <PartCard title="Sub-projects" count={subs.length || undefined} side={may.write && fits && <Button type="button" variant="outline" aria-label="New sub-project" onClick={() => setMaking(true)}><Plus aria-hidden />New</Button>}>
      {subs.length === 0
        ? <p className="text-muted-foreground">{fits ? "No sub-projects. Use them to split a large project, each with its own team and work items." : `${TOO_DEEP}, and this project is on the third level.`}</p>
        : <ul className="grid gap-1">{(all ? subs : subs.slice(0, FEW)).map((s) => <li key={s.id} className="wrap-anywhere"><LinkTo to={toProject(s.id)} onNavigate={onNavigate} className="text-link">{s.name}</LinkTo>{s.status === "archived" && <ArchivedTag />}</li>)}</ul>}
      {subs.length > FEW && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${subs.length}`}</Button>}
      {making && <NewProjectSheet inside={project} onClose={() => setMaking(false)} onNavigate={onNavigate} onChanged={() => void qc.invalidateQueries({ queryKey: PROJECTS })} />}
    </PartCard>
  );
}
