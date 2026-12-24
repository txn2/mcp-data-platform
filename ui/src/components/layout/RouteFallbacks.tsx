import { portalSectionVisible, resolvePortal } from "@/lib/portalAccess";
import { NotHere } from "@/pages/gate/NotHere";
import { AdministratorsOnly, SectionNotYours } from "@/pages/gate/Refusal";
import { useLookAgain } from "@/pages/gate/useLookAgain";
import { useWhatWasMeant } from "@/pages/gate/useWhatWasMeant";
import { useAuthStore } from "@/stores/auth";

// What the shell answers for a path that produced no page. Two are about the
// reader: the page exists and is not theirs. The last is about the address:
// there is no page there at all. None is `components/AccessDenied`, for an
// account that maps to no persona and never reaches the shell.

/** Vite base path, as the shell reads it. */
const BASE = import.meta.env.BASE_URL.replace(/\/+$/, "");
const addressOf = (path: string) => `${BASE}${path}`;

/**
 * AdminOnlyNotice answers for every path under /admin opened by someone who is
 * not an administrator, including ones no page is mounted at. Telling which
 * administrator routes are real is an enumeration nobody needs from a refusal.
 */
export function AdminOnlyNotice() {
  return <AdministratorsOnly onSwitch={useAuthStore((s) => s.logout)} />;
}

/**
 * SectionHiddenNotice is what a portal section renders for a caller whose
 * persona does not include it (#2225). The navigation does not offer the
 * section; this is for a link or a typed path.
 */
export function SectionHiddenNotice({ section, path }: { section: string; path: string }) {
  const email = useAuthStore((s) => s.user?.email);
  const looking = useLookAgain((profile) => portalSectionVisible(path, resolvePortal(profile.portal)));
  return <SectionNotYours section={section} email={email} looking={looking} />;
}

/** PageNotFound is what a path with no page renders (#1359). */
export function PageNotFound({ route, onNavigate }: { route: string; onNavigate: (path: string) => void }) {
  return <Unknown key={route} route={route} onNavigate={onNavigate} />;
}

// Keyed by the address, so the next wrong one is looked for with its own words.
function Unknown({ route, onNavigate }: { route: string; onNavigate: (path: string) => void }) {
  return <NotHere address={addressOf(route)} onOpen={onNavigate} href={addressOf} {...useWhatWasMeant(route)} />;
}
