import { useCallback, useEffect, useState } from "react";
import { currentBuildWatch } from "@/lib/buildWatch";
import { goBack as goBackTo, placeName, recordVisit, visitKind } from "@/lib/goBack";
import { askToLeave } from "@/lib/navigationGuard";
import { isServedRoute, redirectFor } from "@/lib/portalRoutes";
import { pageTitleFor } from "./pageTitles";

/** Vite base path — must match vite.config.ts `base`. */
const BASE = import.meta.env.BASE_URL.replace(/\/+$/, "");

export const routeOf = (path: string) => path.split(/[?#]/)[0] ?? "/";

/**
 * Read the in-app path from the current URL, query string and hash included.
 *
 * The query has to be here. navigate() keeps it on the path it records, so a
 * popstate that rebuilt the path without it would hand a page LESS than the
 * entry it is returning to: pressing Back onto a narrowed library restored the
 * library and dropped the search that narrowed it. Every consumer that wants
 * the bare route strips at the first "?" or "#" for itself.
 */
function readPath(): string {
  const { pathname, search, hash } = window.location;
  const route = pathname.startsWith(BASE)
    ? pathname.slice(BASE.length) || "/activity"
    : pathname;
  return route + search + hash;
}

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/**
 * useAddress is where the reader is, and the one way to go somewhere else.
 *
 * A replace (a redirect to where the reader already is) always goes. A form
 * with unsaved changes is asked about first (#2093). When the platform was
 * upgraded while the page was open, the destination is loaded in full, which
 * fetches the new index.html and runs the new build, once per build (#2727). So
 * is a page the server draws, such as a shared one.
 */
export function useAddress() {
  const [currentPath, setCurrentPath] = useState(readPath);

  // replace: true rewrites the current entry rather than pushing one, which is
  // what a canonical redirect needs: pushing would leave the redirecting path
  // behind, so Back would land on it and redirect forward again (#1359).
  const navigate = useCallback<Navigate>((path, opts) => {
    const target = BASE + path;
    // A navigation to the URL already in the bar (re-selecting the open page,
    // cancelling a form that never changed the path) must not push a duplicate
    // history entry, which would make browser Back appear to do nothing (#709).
    // The search is compared too: without it, the Tools link could never clear
    // a deep-linked selection (#859).
    if (target === window.location.pathname + window.location.search + window.location.hash) {
      setCurrentPath(path);
      return;
    }
    // Read now: whether a tab was pressed is told by the event being handled.
    const how = visitKind(opts?.replace);
    const go = () => {
      if (isServedRoute(routeOf(path)) || (!opts?.replace && currentBuildWatch().reloadOnNavigate())) {
        window.location.assign(target);
        return;
      }
      // Record the path we are leaving so a detail view can offer a wiki-style
      // Back (#709). A tab's address change rewrites the entry rather than
      // adding one (#3000); the page left names itself (a project, a
      // collection), else its section, for the next page's "Back to" (#2992).
      const from = readPath();
      setCurrentPath(path);
      recordVisit(target, from, how, () => placeName() ?? pageTitleFor(routeOf(from)));
    };
    if (opts?.replace) go();
    else askToLeave(go);
  }, []);

  /**
   * The way back from a detail page: to the entry the reader came from, which
   * keeps its filters and scroll (#1470), or to the section for a page opened
   * cold.
   */
  const goBack = useCallback((fallback: string) => goBackTo(navigate, fallback), [navigate]);

  useEffect(() => {
    const onPop = () => setCurrentPath(readPath());
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  // A path that names a surface which moved, or that carries a trailing slash,
  // is sent to the one the reader meant. That table lives in lib/portalRoutes
  // so the redirects and the recognition cannot disagree (#1359).
  const redirectTo = redirectFor(currentPath);
  useEffect(() => {
    if (redirectTo) navigate(redirectTo, { replace: true });
  }, [redirectTo, navigate]);

  return { currentPath, route: routeOf(currentPath), redirecting: redirectTo !== null, navigate, goBack };
}
