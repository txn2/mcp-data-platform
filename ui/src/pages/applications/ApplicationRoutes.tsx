import { ApprovalOpenPage, ApprovalsPage } from "@/pages/approvals/ApprovalsPage";
import { goBack } from "@/lib/goBack";
import { SiteRoutes } from "@/pages/sites/SiteRoutes";
import { ApplicationDetailPage } from "./ApplicationDetailPage";
import { ApplicationsPage } from "./ApplicationsPage";

// ApplicationRoutes is the portal's Applications section (#2411): the listing
// and one application, and the Approvals queue a form's public use is
// approved through (#2494). It owns its route matching, as the Automations
// section does, so the shell mounts the section rather than each of its pages.
export function ApplicationRoutes({
  route,
  onNavigate,
}: {
  route: string;
  onNavigate: (path: string) => void;
}) {
  if (route === "/sites" || route.startsWith("/sites/")) return <SiteRoutes route={route} onNavigate={onNavigate} />;
  if (route === "/applications") return <ApplicationsPage onNavigate={onNavigate} />;
  if (route === "/approvals") return <ApprovalsPage onNavigate={onNavigate} />;
  // One request, open to the people it names whatever their areas (#2907).
  const request = route.match(/^\/approvals\/([^/]+)$/);
  if (request) return <ApprovalOpenPage id={decodeURIComponent(request[1]!)} onNavigate={onNavigate} />;
  const detail = route.match(/^\/applications\/([^/]+)$/);
  if (!detail) return null;
  return (
    <ApplicationDetailPage
      app={decodeURIComponent(detail[1]!)}
      onNavigate={onNavigate}
      onBack={() => goBack(onNavigate, "/applications")}
    />
  );
}
