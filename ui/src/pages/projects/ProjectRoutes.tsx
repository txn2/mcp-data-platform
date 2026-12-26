import { ProjectFrame, PARTS, type Part } from "./frame/ProjectFrame";
import { KnowledgePage } from "./knowledge/KnowledgePage";
import { ProjectsPage } from "./list/ProjectsPage";
import type { Navigate, PartProps } from "./words";
import { OverviewPage } from "./overview/OverviewPage";
import { DetailsPage } from "./details/DetailsPage";
import { ResourcesPage } from "./resources/ResourcesPage";
import { TeamPage } from "./team/TeamPage";
import { TimelinePage } from "./timeline/TimelinePage";
import { ThingPage } from "./work/item/ThingPage";
import { MyWorkPage } from "./work/mine/MyWorkPage";
import { WorkPage } from "./work/WorkPage";

/** What an address of a project names: "/projects/p1/work/OPS-41" is a work item in its Work. */
export function readProjectPath(path: string): { id: string; part: Part; inside: string } {
  const [, , id = "", part = "", inside = ""] = path.split(/[?#]/)[0]!.split("/");
  return { id: decodeURIComponent(id), part: PARTS.find(([p]) => p === part)?.[0] ?? "overview", inside: decodeURIComponent(inside) };
}

/** The projects a person can open, one project with its parts, and their own work in all of them (#2892, #3261). */
export function ProjectRoutes({ route, location = route, onNavigate }: { route: string; location?: string; onNavigate: Navigate }) {
  if (route === "/my-work") return <MyWorkPage location={location} onNavigate={onNavigate} />;
  if (route === "/projects") return <ProjectsPage currentPath={location} onNavigate={onNavigate} />;
  if (!route.startsWith("/projects/")) return null;
  const { id, part, inside } = readProjectPath(route);
  return (
    <ProjectFrame key={id} id={id} part={part} onNavigate={onNavigate}>
      {(project, may) => <Inside part={part} inside={inside} project={project} may={may} location={location} onNavigate={onNavigate} />}
    </ProjectFrame>
  );
}

function Inside({ part, inside, ...props }: PartProps & { part: Part; inside: string }) {
  if (part === "work") return inside ? <ThingPage key={inside} reference={inside} {...props} /> : <WorkPage {...props} />;
  if (part === "overview") return <OverviewPage {...props} />;
  if (part === "knowledge") return <KnowledgePage {...props} page={inside} />;
  if (part === "timeline") return <TimelinePage {...props} />;
  if (part === "resources") return <ResourcesPage {...props} />;
  if (part === "details") return <DetailsPage {...props} />;
  return <TeamPage {...props} />;
}
