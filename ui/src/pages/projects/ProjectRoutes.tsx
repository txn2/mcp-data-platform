import { ProjectPage } from "./ProjectPage";
import { ProjectsPage } from "./ProjectsPage";

// ProjectRoutes is the portal's Projects section (#2892): the list, and one
// project with its tabs.
export function ProjectRoutes({ route, location = route, onNavigate }: { route: string; location?: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  if (route === "/projects") return <ProjectsPage onNavigate={onNavigate} />;
  if (route.startsWith("/projects/")) return <ProjectPage path={route} location={location} onNavigate={onNavigate} />;
  return null;
}
