import { usePortalAccess } from "@/hooks/usePortalAccess";
import { ProjectFrame, PARTS, type Part } from "./frame/ProjectFrame";
import { KnowledgePage } from "./knowledge/KnowledgePage";
import { ProjectsPage } from "./list/ProjectsPage";
import type { Navigate, PartProps } from "./words";
import { OverviewPage } from "./overview/OverviewPage";
import { DetailsPage } from "./details/DetailsPage";
import { DiscussionsPage } from "./discussions/DiscussionsPage";
import { ProjectChatPage } from "./discussions/ProjectChatPage";
import { TopicPage } from "./discussions/topic/TopicPage";
import { ReportsPage } from "./reports/ReportsPage";
import { ResourcesPage } from "./resources/ResourcesPage";
import { TeamPage } from "./team/TeamPage";
import { TimelinePage } from "./timeline/TimelinePage";
import { ThingPage } from "./work/item/ThingPage";
import { WorkPage } from "./work/WorkPage";

/** What an address of a project names: "/projects/p1/work/OPS-41" is a work item in its Work. */
export function readProjectPath(path: string): { id: string; part: Part; inside: string } {
  const [, , id = "", part = "", inside = ""] = path.split(/[?#]/)[0]!.split("/");
  return { id: decodeURIComponent(id), part: PARTS.find(([p]) => p === part)?.[0] ?? "overview", inside: decodeURIComponent(inside) };
}

/** The projects a person can open, and one project with its parts (#2892). */
export function ProjectRoutes({ route, location = route, onNavigate }: { route: string; location?: string; onNavigate: Navigate }) {
  const { feedback } = usePortalAccess();
  if (route === "/projects") return <ProjectsPage currentPath={location} onNavigate={onNavigate} />;
  if (!route.startsWith("/projects/")) return null;
  const { id, part: named, inside } = readProjectPath(route);
  // The Discussions belong to the Feedback area: without it a project has no such part.
  const part = named === "discussions" && !feedback ? "overview" : named;
  return (
    <ProjectFrame key={id} id={id} part={part} thing={part === "work" && inside !== ""} onNavigate={onNavigate}>
      {(project, may) => <Inside part={part} inside={inside} project={project} may={may} location={location} onNavigate={onNavigate} />}
    </ProjectFrame>
  );
}

function Inside({ part, inside, ...props }: PartProps & { part: Part; inside: string }) {
  if (part === "work") return inside ? <ThingPage key={inside} reference={inside} {...props} /> : <WorkPage {...props} />;
  if (part === "discussions" && inside === "chat") return <ProjectChatPage {...props} />;
  if (part === "discussions") return inside ? <TopicPage key={inside} topic={inside} {...props} /> : <DiscussionsPage {...props} />;
  if (part === "knowledge") return <KnowledgePage {...props} page={inside} />;
  const Page = PAGES[part];
  return <Page {...props} />;
}

const PAGES: Record<Exclude<Part, "work" | "discussions" | "knowledge">, (props: PartProps) => React.ReactNode> = {
  overview: OverviewPage, reports: ReportsPage, timeline: TimelinePage, resources: ResourcesPage, details: DetailsPage, team: TeamPage,
};
