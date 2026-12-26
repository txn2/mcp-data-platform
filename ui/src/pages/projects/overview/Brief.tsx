import { useState } from "react";
import { Pencil } from "lucide-react";

import type { ProjectAbout } from "@/api/portal/hooks/projectItems";
import { Button, IconButton } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { When } from "@/components/ui/values";
import { cn } from "@/lib/utils";
import { PageText } from "../inside/PageText";
import { PartCard, PersonName } from "../parts";
import { toPage, type May, type Navigate } from "../words";

const LONG = 1_200;

/** Nothing but the headings a new brief starts with. */
const onlyHeadings = (body: string) => body.split("\n").every((l) => !l.trim() || /^#{1,6}\s/.test(l));

const NoBrief = ({ failed, onAgain }: { failed: boolean; onAgain: () => void }) => (failed ? <NotLoaded small what="The description" onRetry={onAgain} /> : <Loading label="Loading the description"><div className="grid gap-2.5 py-1">{["w-4/5", "w-3/4", "w-2/5"].map((w) => <Skeleton key={w} className={cn("h-3", w)} />)}</div></Loading>);

/** The first page of the project's knowledge: what it is for, where it stands and what was decided. */
export function Brief({ project, about, failed, may, onAgain, onFollow, onNavigate }: {
  project: string;
  about?: ProjectAbout;
  failed: boolean;
  may: May;
  onAgain: () => void;
  /** Opens what a link in the brief leads to. */
  onFollow: Navigate;
  onNavigate: Navigate;
}) {
  const brief = about?.brief;
  if (!about) return <PartCard title="About this project"><NoBrief failed={failed} onAgain={onAgain} /></PartCard>;
  const edit = brief ? toPage(project, brief.id, true) : `/projects/${encodeURIComponent(project)}/knowledge`;
  const write = () => onNavigate(edit);
  if (!brief?.body || onlyHeadings(brief.body)) return <PartCard title="About this project"><NotWritten started={Boolean(brief?.body?.trim())} write={may.write} onWrite={write} /></PartCard>;
  return <Kept project={project} brief={brief} onEdit={may.write ? write : undefined} onFollow={onFollow} onNavigate={onNavigate} />;
}

function Kept({ project, brief, onEdit, onFollow, onNavigate }: { project: string; brief: NonNullable<ProjectAbout["brief"]>; onEdit?: () => void; onFollow: Navigate; onNavigate: Navigate }) {
  return (
    <PartCard
      title="About this project"
      side={<>
        {onEdit && <IconButton label="Edit" variant="ghost" onClick={onEdit}><Pencil aria-hidden /></IconButton>}
        <Button type="button" variant="link" className="px-1" onClick={() => onNavigate(toPage(project, brief.id))}>Open page</Button>
      </>}
    >
      <Written body={brief.body ?? ""} onFollow={onFollow} />
      <p className="text-xs text-muted-foreground">Last edited by <PersonName email={brief.updated_by ?? ""} you="you" /> <When at={brief.updated_at} /></p>
    </PartCard>
  );
}

function NotWritten({ started, write, onWrite }: { /** Its headings are there. */ started: boolean; write: boolean; onWrite: () => void }) {
  return (
    <>
      <p className="text-muted-foreground">{write ? "Describe the goal, the current status and the decisions made. Assistants read this when they work on the project." : "No description yet."}</p>
      {write && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={onWrite}><Pencil aria-hidden />{started ? "Continue writing" : "Add a description"}</Button>}
    </>
  );
}

function Written({ body, onFollow }: { body: string; onFollow: Navigate }) {
  const [all, setAll] = useState(false);
  const cut = body.length > LONG && !all;
  return (
    <>
      <div className={cn(cut && "max-h-80 overflow-hidden mask-b-from-70%")} inert={cut}><PageText small body={body} onFollow={onFollow} /></div>
      {body.length > LONG && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show more"}</Button>}
    </>
  );
}
