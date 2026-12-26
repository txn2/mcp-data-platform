import { SITE_ROUTES, SITE_TABS } from "@/lib/portalRoutes";
import type { Navigate } from "./words";
import { FilePage } from "./file/FilePage";
import { SitePage } from "./frame/SitePage";
import { SitesPage } from "./list/SitesPage";
import { ReleaseFilePage } from "./releases/ReleaseFilePage";

// SiteRoutes is the portal's Sites section (#2559): the listing, a site with
// its tabs, one release, and one of dev's files opened to edit (#2590). It
// matches with the patterns the shell knows routes by (#2622), so an address
// it renders is never also the not-found page, and one it has no page for
// renders nothing under that page.
export function SiteRoutes({ route, location, onNavigate }: { route: string; /** The address with its search. */ location: string; onNavigate: Navigate }) {
  if (route === "/sites") return <SitesPage currentPath={location} onNavigate={onNavigate} />;
  const releaseFile = route.match(SITE_ROUTES.releaseFile);
  if (releaseFile) {
    return <ReleaseFilePage site={decodeURIComponent(releaseFile[1]!)} number={Number(releaseFile[2])} path={decodeURIComponent(releaseFile[3]!)} location={location} onNavigate={onNavigate} />;
  }
  const release = route.match(SITE_ROUTES.release);
  if (release) {
    return <SitePage name={decodeURIComponent(release[1]!)} tab="releases" location={location} onNavigate={onNavigate} />;
  }
  const file = route.match(SITE_ROUTES.file);
  if (file) {
    return <FilePage site={decodeURIComponent(file[1]!)} path={decodeURIComponent(file[3]!)} fresh={file[2] === "newfile"} location={location} onNavigate={onNavigate} />;
  }
  const detail = route.match(SITE_ROUTES.site);
  if (!detail) return null;
  const tab = SITE_TABS.find((t) => t === detail[2]) ?? "environments";
  return <SitePage name={decodeURIComponent(detail[1]!)} tab={tab} location={location} onNavigate={onNavigate} />;
}
