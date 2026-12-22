import { ProjectPage } from "./ProjectPage";
import { ProjectsPage } from "./ProjectsPage";
import { MyWorkPage } from "./work/MyWorkPage";

// ProjectRoutes is the portal's Projects section (#2892): the list, one
// project with its tabs, and My work, the reader's work across them (#3261).
export function ProjectRoutes({ route, location = route, onNavigate }: { route: string; location?: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  if (route === "/my-work") return <MyWorkPage onNavigate={onNavigate} />;
  if (route === "/projects") return <ProjectsPage onNavigate={onNavigate} />;
  if (route.startsWith("/projects/")) return <ProjectPage path={route} location={location} onNavigate={onNavigate} />;
  return null;
}
