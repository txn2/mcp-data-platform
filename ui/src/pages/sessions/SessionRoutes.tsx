import { SessionPage } from "./page/SessionPage";
import { SessionsList } from "./SessionsList";

type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** Everyone's sessions, and one of them, for an administrator. */
export function SessionRoutes({ route, currentPath, onNavigate }: { route: string; currentPath: string; onNavigate: Navigate }) {
  const [, id] = /^\/admin\/sessions\/(.+)$/.exec(route) ?? [];
  if (id) return <SessionPage key={id} all id={decodeURIComponent(id)} currentPath={currentPath} onNavigate={onNavigate} />;
  return route === "/admin/sessions" ? <SessionsList all currentPath={currentPath} onNavigate={onNavigate} /> : null;
}
