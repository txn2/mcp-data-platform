import { ProjectPage } from "./ProjectPage";
import { ProjectsPage } from "./ProjectsPage";

// ProjectRoutes is the portal's Projects section (#2892): the list, and one
// project with its tabs.
export function ProjectRoutes({ route, onNavigate }: { route: string; onNavigate: (path: string) => void }) {
  if (route === "/projects") return <ProjectsPage onNavigate={onNavigate} />;
  if (route.startsWith("/projects/")) return <ProjectPage path={route} onNavigate={onNavigate} />;
  return null;
}
