import { useState } from "react";
import { ArchiveRestore } from "lucide-react";

import { useArchiveProject, useProjectHeader, projectDeleted, type ProjectHeader } from "@/api/portal/hooks/projectHeader";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useIsMobile } from "@/hooks/useIsMobile";
import { usePlaceName } from "@/lib/goBack";
import { useOwnHeading } from "@/lib/pageHeading";
import { sayCount } from "@/lib/values";
import { mayDo, toProject, type May, type Navigate } from "../words";
import { AddMenu, MoreMenu } from "./ProjectMenus";
import { ProjectFacts } from "./ProjectFacts";
import { ProjectCrumbs, ProjectLost } from "./ProjectPlace";

export const PARTS = [
  ["overview", "Overview", ""],
  ["work", "Work", "/work"],
  ["timeline", "Timeline", "/timeline"],
  ["knowledge", "Knowledge", "/knowledge"],
  ["resources", "Resources", "/resources"],
  ["team", "Team", "/team"],
  ["details", "Details", "/details"],
] as const;

export type Part = (typeof PARTS)[number][0];

/** The top of every page of a project (#3316), and the part of it that is open. */
export function ProjectFrame({ id, part, onNavigate, children }: {
  id: string;
  part: Part;
  onNavigate: Navigate;
  children: (project: ProjectHeader, may: May) => React.ReactNode;
}) {
  const { data, error, isFetching, refetch } = useProjectHeader(id);
  usePlaceName(data?.name);
  if (error && !(data && isPassing(error))) return <ProjectLost deleted={projectDeleted(error)} missing={isMissing(error)} busy={isFetching} onAgain={() => void refetch()} onNavigate={onNavigate} />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      {data ? <Head project={data} part={part} onNavigate={onNavigate} /> : <Waiting onNavigate={onNavigate} />}
      <Tabs value={part} onValueChange={(to) => onNavigate(toProject(id, PARTS.find(([p]) => p === to)![2]))}>
        <TabsList aria-label="Parts of this project">
          {PARTS.map(([p, label]) => <TabsTrigger key={p} value={p}>{label}<TabCount project={data} part={p} /></TabsTrigger>)}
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
  if (part !== "work" || p.open === 0) return null;
  return (
    <>
      <span className="font-normal text-muted-foreground">{sayCount(p.open)}<span className="sr-only"> open</span></span>
      {p.late > 0 && <span className="text-xs font-semibold text-destructive">{sayCount(p.late)} late</span>}
    </>
  );
}

function Title({ children }: { children: React.ReactNode }) {
  useOwnHeading();
  return <h1 tabIndex={-1} className="line-clamp-3 min-w-0 text-lg font-semibold wrap-anywhere outline-none" title={typeof children === "string" ? children : undefined}>{children}</h1>;
}

function Head({ project: p, part, onNavigate }: { project: ProjectHeader; part: Part; onNavigate: Navigate }) {
  const phone = useIsMobile();
  const may = mayDo(p.role);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <ProjectCrumbs project={p} onNavigate={onNavigate} />
      <div className="flex items-start justify-between gap-2 max-md:gap-1">
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2 pt-1">
          <Title>{p.name}</Title>
          {p.status === "archived" && <span className="rounded-sm bg-muted px-1.5 text-xs font-medium">Archived</span>}
        </div>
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
      Everything in it is still here, and still works.
      {may.lead && <div><Button type="button" variant="link" className="-ml-1 px-1" busy={archive.isPending && "Saving…"} onClick={() => archive.mutate("active")}><ArchiveRestore aria-hidden />Make it active again</Button></div>}
      {archive.isError && <p className="text-destructive">It was not changed: {archive.error.message}</p>}
    </Note>
  );
}

const LONG = 260;

function Purpose({ project: { id, description }, may, onNavigate }: { project: ProjectHeader; may: May; onNavigate: Navigate }) {
  const [all, setAll] = useState(false);
  if (!description) return may.write ? <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => onNavigate(toProject(id, "/details"))}>Say what it is for</Button> : null;
  return (
    <div className="max-w-205">
      <p className={`wrap-anywhere whitespace-pre-line ${all ? "" : "line-clamp-3"}`}>{description}</p>
      {description.length > LONG && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all of it"}</Button>}
    </div>
  );
}

function Waiting({ onNavigate }: { onNavigate: Navigate }) {
  return (
    <div className="grid gap-2.5">
      <ProjectCrumbs onNavigate={onNavigate} />
      <div role="status" aria-label="Loading the project" className="grid gap-2.5"><Skeleton className="h-5.5 w-55" /><Skeleton className="h-3 w-4/5 max-w-95" /></div>
    </div>
  );
}
