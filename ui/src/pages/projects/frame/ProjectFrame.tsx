import { useState } from "react";
import { ArchiveRestore } from "lucide-react";

import { useArchiveProject, useProjectHeader, projectDeleted, type ProjectHeader } from "@/api/portal/hooks/projectHeader";
import { RecordOpen } from "@/components/library/RecordOpen";
import { StarOf } from "@/components/library/StarOf";
import { PaneButton } from "@/components/patterns/PaneButton";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useIsMobile } from "@/hooks/useIsMobile";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { usePlaceName } from "@/lib/goBack";
import { useOwnHeading } from "@/lib/pageHeading";
import type { PROJECT_TABS } from "@/lib/portalRoutes";
import { sayCount } from "@/lib/values";
import { ProjectLogButton } from "../logs/LogButton";
import { mayDo, toProject, type May, type Navigate } from "../words";
import { AddMenu, MoreMenu } from "./ProjectMenus";
import { ProjectFacts } from "./ProjectFacts";
import { ProjectCrumbs, ProjectLost } from "./ProjectPlace";

/** A part of a project: a tab whose address the portal knows, or the overview. */
export type Part = "overview" | (typeof PROJECT_TABS)[number];

export const PARTS = [
  ["overview", "Overview", ""],
  ["work", "Work", "/work"],
  ["discussions", "Discussions", "/discussions"],
  ["timeline", "Timeline", "/timeline"],
  ["reports", "Reports", "/reports"],
  ["knowledge", "Knowledge", "/knowledge"],
  ["resources", "Resources", "/resources"],
  ["team", "Team", "/team"],
  ["details", "Details", "/details"],
] as const satisfies readonly (readonly [Part, string, string])[];

/** The top of every page of a project (#3316), and the part of it that is open. */
export function ProjectFrame({ id, part, thing, onNavigate, children }: {
  id: string;
  part: Part;
  /** An epic or a work item is open, whose page has its own Log button. */
  thing: boolean;
  onNavigate: Navigate;
  children: (project: ProjectHeader, may: May) => React.ReactNode;
}) {
  const { data, error, isFetching, refetch } = useProjectHeader(id);
  const { feedback } = usePortalAccess();
  usePlaceName(data?.name);
  if (error && !(data && isPassing(error))) return <ProjectLost deleted={projectDeleted(error)} missing={isMissing(error)} busy={isFetching} onAgain={() => void refetch()} onNavigate={onNavigate} />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      {data && <RecordOpen kind="project" id={data.id} />}
      {data ? <Head project={data} part={part} thing={thing} onNavigate={onNavigate} /> : <Waiting part={part} onNavigate={onNavigate} />}
      <Tabs value={part} onValueChange={(to) => onNavigate(toProject(id, PARTS.find(([p]) => p === to)![2]))}>
        <TabsList aria-label="Project sections">
          {PARTS.filter(([p]) => p !== "discussions" || feedback).map(([p, label]) => <TabsTrigger key={p} value={p}>{label}<TabCount project={data} part={p} /></TabsTrigger>)}
        </TabsList>
        <TabsContent value={part} className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
          {data && children(data, mayDo(data.role))}
        </TabsContent>
      </Tabs>
    </div>
  );
}

const statusOf = (e: unknown) => (e as { status?: number } | null)?.status ?? 0;
const isMissing = (e: unknown) => statusOf(e) === 404;
/** The page that is there already stays while the server does not answer. */
const isPassing = (e: unknown) => ![404, 410, 403].includes(statusOf(e));

function TabCount({ project: p, part }: { project?: ProjectHeader; part: Part }) {
  if (!p) return null;
  if (part === "team") return <span className="font-normal text-muted-foreground">{sayCount(p.people)}<span className="sr-only"> people</span></span>;
  if (part === "discussions") return <TopicCount topics={p.topics} />;
  if (part !== "work" || p.open === 0) return null;
  return (
    <>
      <span className="font-normal text-muted-foreground">{sayCount(p.open)}<span className="sr-only"> open</span></span>
      {p.late > 0 && <span className="text-xs font-semibold text-destructive">{sayCount(p.late)} overdue</span>}
    </>
  );
}

function TopicCount({ topics }: Pick<ProjectHeader, "topics">) {
  if (!topics?.open) return null;
  return (
    <>
      <span className="font-normal text-muted-foreground">{sayCount(topics.open)}<span className="sr-only"> open</span></span>
      {topics.new > 0 && <span className="text-xs font-semibold text-link">{sayCount(topics.new)} new</span>}
    </>
  );
}

function Title({ children }: { children: React.ReactNode }) {
  useOwnHeading();
  return <h1 tabIndex={-1} className="line-clamp-3 min-w-0 text-lg font-semibold wrap-anywhere outline-none" title={typeof children === "string" ? children : undefined}>{children}</h1>;
}

function Head({ project: p, part, thing, onNavigate }: { project: ProjectHeader; part: Part; thing: boolean; onNavigate: Navigate }) {
  const phone = useIsMobile();
  const may = mayDo(p.role);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <ProjectCrumbs project={p} onNavigate={onNavigate} />
      <div className="flex items-start justify-between gap-2 max-md:gap-1">
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2 pt-1">
          <Title>{p.name}</Title>
          <span className="-my-1 -ml-1"><StarOf kind="project" id={p.id} /></span>
          {p.status === "archived" && <span className="rounded-sm bg-muted px-1.5 text-xs font-medium">Archived</span>}
        </div>
        <PaneButton />
        {!phone && <ProjectLogButton project={p} write={may.write && !thing} />}
        {may.write && <AddMenu project={p} may={may} main={part === "overview" || part === "details"} onNavigate={onNavigate} />}
        <MoreMenu project={p} may={may} onNavigate={onNavigate} />
      </div>
      <ProjectFacts project={p} short={phone && part !== "overview"} onNavigate={onNavigate} />
      {p.status === "archived" && <Archived project={p} may={may} />}
      {part === "overview" && <Purpose project={p} may={may} onNavigate={onNavigate} />}
    </div>
  );
}

function Archived({ project, may }: { project: ProjectHeader; may: May }) {
  const archive = useArchiveProject(project.id);
  return (
    <Note title="This project is archived.">
      Its content is still available.
      {may.lead && <div><Button type="button" variant="link" className="-ml-1 px-1" busy={archive.isPending && "Saving…"} onClick={() => archive.mutate("active")}><ArchiveRestore aria-hidden />Restore</Button></div>}
      {archive.isError && <p className="text-destructive">The project could not be restored: {archive.error.message}</p>}
    </Note>
  );
}

const LONG = 260;

function Purpose({ project: { id, description }, may, onNavigate }: { project: ProjectHeader; may: May; onNavigate: Navigate }) {
  const [all, setAll] = useState(false);
  if (!description) return may.write ? <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => onNavigate(toProject(id, "/details"))}>Add a description</Button> : null;
  return (
    <div className="max-w-205">
      <p className={`wrap-anywhere whitespace-pre-line ${all ? "" : "line-clamp-3"}`}>{description}</p>
      {description.length > LONG && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show more"}</Button>}
    </div>
  );
}

function Waiting({ part, onNavigate }: { part: Part; onNavigate: Navigate }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <ProjectCrumbs onNavigate={onNavigate} />
      <div role="status" aria-label="Loading the project" className="contents">
        <div className="flex min-h-control items-start justify-between gap-2"><Skeleton className="mt-2 h-5 w-55" /><PaneButton /></div>
        <div className="flex h-6 items-center"><Skeleton className="h-3 w-4/5 max-w-140" /></div>
        {part === "overview" && <div className="flex h-5 items-center"><Skeleton className="h-3 w-3/5 max-w-95" /></div>}
      </div>
    </div>
  );
}
