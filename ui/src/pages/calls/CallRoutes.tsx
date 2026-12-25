import { CallsList } from "./CallsList";
import { CallPage } from "./page/CallPage";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** Everyone's calls, and one of them, for an administrator. */
export function CallRoutes({ route, currentPath, onNavigate }: { route: string; currentPath: string; onNavigate: Navigate }) {
  const [, id] = /^\/admin\/calls\/(.+)$/.exec(route) ?? [];
  if (id) return <CallPage all id={decodeURIComponent(id)} onNavigate={onNavigate} />;
  return route === "/admin/calls" ? <CallsList all currentPath={currentPath} onNavigate={onNavigate} /> : null;
}
