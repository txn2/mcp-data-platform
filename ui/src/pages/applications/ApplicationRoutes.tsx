import { ApprovalsPage } from "@/pages/approvals/ApprovalsPage";
import { RequestPage } from "@/pages/approvals/RequestPage";
import { APPLICATION_ROUTE } from "@/lib/portalRoutes";
import { ApplicationPage } from "./ApplicationPage";
import { ApplicationsPage } from "./ApplicationsPage";
import type { Navigate, Tab } from "./words";

/** The pages of applications (#2411), and the requests that wait for a person's approval (#2494). */
export function ApplicationRoutes({ route, currentPath, onNavigate }: { route: string; currentPath: string; onNavigate: Navigate }) {
  if (route === "/applications") return <ApplicationsPage currentPath={currentPath} onNavigate={onNavigate} />;
  if (route === "/approvals") return <ApprovalsPage currentPath={currentPath} onNavigate={onNavigate} />;
  // One request, open to the people it names whatever their areas (#2907).
  const request = /^\/approvals\/([^/]+)$/.exec(route);
  if (request) return <RequestPage key={request[1]} id={decodeURIComponent(request[1]!)} onNavigate={onNavigate} />;
  const [, app, tab] = APPLICATION_ROUTE.exec(route) ?? [];
  if (!app) return null;
  // Another application starts afresh; another tab of the same one does not.
  return <ApplicationPage key={app} app={decodeURIComponent(app)} tab={(tab ?? "overview") as Tab} currentPath={currentPath} onNavigate={onNavigate} />;
}
