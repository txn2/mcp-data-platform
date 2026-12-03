import { PeoplePage } from "./PeoplePage";
import { PersonPage } from "./PersonPage";

// AdminUserRoutes is the Users section (#2269, #2883): the list and one
// person's page, addressed by the address the person's records are kept
// under.

const PERSON_ROUTE = /^\/admin\/users\/([^/]+)$/;

export function AdminUserRoutes({
  route,
  onNavigate,
  onBack,
}: {
  route: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
  onBack: (fallback: string) => void;
}) {
  if (route === "/admin/users") return <PeoplePage onNavigate={onNavigate} />;
  const m = route.match(PERSON_ROUTE);
  if (!m) return null;
  return <PersonPage email={decodeURIComponent(m[1]!)} onBack={() => onBack("/admin/users")} />;
}
