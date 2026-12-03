import { ViewPage } from "./ViewPage";
import { ViewsPage } from "./ViewsPage";

/** VIEW_ROUTE matches one saved view's address (#2505). */
export const VIEW_ROUTE = /^\/views\/([^/]+)$/;

/**
 * ViewRoutes is the Views section (#2505): the list at /views and one view at
 * /views/<id>. It owns its matching so the shell composes the section.
 */
export function ViewRoutes({ route, onNavigate }: { route: string; onNavigate: (path: string) => void }) {
  const match = route.match(VIEW_ROUTE);
  if (match) return <ViewPage key={match[1]} viewId={decodeURIComponent(match[1]!)} onNavigate={onNavigate} />;
  if (route === "/views") return <ViewsPage onNavigate={onNavigate} />;
  return null;
}
