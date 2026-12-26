import { UserPage } from "./UserPage";
import { UsersPage } from "./UsersPage";
import { LIST } from "./words";

const ONE = /^\/admin\/users\/([^/]+)(?:\/([^/]+))?$/;

/** The addresses under Users: the list, and one user with the tab that is open. */
export function UserRoutes({ route, currentPath, onNavigate }: { route: string; currentPath: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  if (route === LIST) return <UsersPage currentPath={currentPath} onNavigate={onNavigate} />;
  const [, email, tab = ""] = ONE.exec(route) ?? [];
  return email ? <UserPage key={email} email={decodeURIComponent(email)} tab={tab} onNavigate={onNavigate} /> : null;
}
