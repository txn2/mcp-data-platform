import { Fragment } from "react";
import { ChevronDown, Lock, Trash2, TriangleAlert, Users } from "lucide-react";

import type { DeletedProject, ProjectHeader } from "@/api/portal/hooks/projectHeader";
import { Person } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Say } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { useOwnHeading } from "@/lib/pageHeading";
import { toProject, type Navigate } from "../words";
import { TextMenu } from "./TextMenu";

const LINK = "-ml-1 min-w-0 px-1 font-normal text-muted-foreground no-underline hover:underline md:h-6.5";
const HIDDEN = "You are not on the project above this one. Its name is shown to its team only. Ask a Lead of this project who runs it.";

/** Where a project is: the projects above it, up to the one it is in. */
export function ProjectCrumbs({ project, onNavigate }: { project?: ProjectHeader; onNavigate: Navigate }) {
  const above = project?.path ?? [];
  return (
    <nav aria-label="Where this is" className="flex min-w-0 flex-wrap items-center text-muted-foreground">
      <Button type="button" variant="link" className={LINK} onClick={() => onNavigate("/projects")}>Projects</Button>
      {project?.parent_hidden && (
        <>
          <span aria-hidden className="px-1">/</span>
          <TextMenu
            text={<><Lock aria-hidden className="size-3.5" />A project you cannot open<ChevronDown aria-hidden className="size-3.5" /></>}
            heading={HIDDEN}
            groups={[[{ id: "team", label: "See who the Leads are", icon: Users, onSelect: () => onNavigate(toProject(project.id, "/team")) }]]}
          />
        </>
      )}
      {above.map((p) => (
        <Fragment key={p.id}>
          <span aria-hidden className="px-1">/</span>
          <Button type="button" variant="link" className={`${LINK} max-w-full md:max-w-80`} title={p.name} onClick={() => onNavigate(toProject(p.id))}><span className="truncate">{p.name}</span></Button>
        </Fragment>
      ))}
    </nav>
  );
}

function LostPage({ children, onNavigate }: { children: React.ReactNode; onNavigate: Navigate }) {
  useOwnHeading();
  return (
    <div className="grid max-w-190 grid-cols-[minmax(0,1fr)] gap-3">
      <ProjectCrumbs onNavigate={onNavigate} />
      <h1 className="sr-only">Project</h1>
      <Card className="px-5 py-0">{children}</Card>
    </div>
  );
}

/** Why there is no project to show. */
export function ProjectLost({ deleted, missing, busy, onAgain, onNavigate }: { deleted: DeletedProject | null; missing: boolean; busy: boolean; onAgain: () => void; onNavigate: Navigate }) {
  const back = <Button type="button" onClick={() => onNavigate("/projects")}>Go to Projects</Button>;
  if (deleted) {
    return (
      <LostPage onNavigate={onNavigate}>
        <Say icon={Trash2} title={deleted.name ? `“${deleted.name}” was deleted` : "This project was deleted"} actions={back}>
          {deleted.by && <span className="mb-1 flex flex-wrap items-center gap-1.5"><Person email={deleted.by} />{deleted.at && <When at={deleted.at} />}</span>}
          The sites, assets and tables that were linked to it stay where they are.
        </Say>
      </LostPage>
    );
  }
  if (missing) return <LostPage onNavigate={onNavigate}><Say icon={Lock} title="You are not on this project, or it does not exist" actions={back}>Check the address. If someone sent it to you, ask them to have you added to the team.</Say></LostPage>;
  return <LostPage onNavigate={onNavigate}><Say error icon={TriangleAlert} title="This project could not be loaded" actions={<Button type="button" busy={busy && "Trying…"} onClick={onAgain}>Try again</Button>}>The server did not answer. Nothing is lost.</Say></LostPage>;
}
