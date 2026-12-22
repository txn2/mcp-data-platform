import { Suspense, lazy, useState, useEffect, useCallback, useRef } from "react";
import { PageArea } from "./PageArea";
import { Sidebar } from "./Sidebar";
import { Header } from "./Header";
import { MobileSidebarOverlay } from "./MobileSidebarOverlay";
import { useIsMobile } from "@/hooks/useIsMobile";
import { usePortalFavicon } from "@/hooks/usePortalFavicon";
import { useBranding } from "@/api/portal/hooks";
import { useAuthStore } from "@/stores/auth";

// Every page below is its own chunk. The shell used to import all of them
// statically, which put the whole portal — CodeMirror, the chart library, the
// diagram engine and thirty pages — into one 3.1 MB script that a cold cache
// had to download and evaluate before it could paint anything, on every route
// including the login screen (#1351). Now a visit fetches the shell and the
// one page it landed on.
//
// Each page keeps its named export, so it stays importable by name from its
// tests; lazy() is given the {default} shape it wants at this call site, which
// also preserves each page's prop types.

// Portal pages (everyone)
const ActivityRoutes = lazy(() =>
  import("@/pages/activity/ActivityRoutes").then((m) => ({ default: m.ActivityRoutes })),
);
const MyAssetsPage = lazy(() =>
  import("@/pages/assets/MyAssetsPage").then((m) => ({ default: m.MyAssetsPage })),
);
// Home and the tidying views (#2504, #2509).
const HomePage = lazy(() => import("@/pages/library/HomePage").then((m) => ({ default: m.HomePage })));
const TrashPage = lazy(() => import("@/pages/library/TrashPage").then((m) => ({ default: m.TrashPage })));
const UnusedPage = lazy(() => import("@/pages/library/UnusedPage").then((m) => ({ default: m.UnusedPage })));
const DuplicatesPage = lazy(() => import("@/pages/library/DuplicatesPage").then((m) => ({ default: m.DuplicatesPage })));
const ViewRoutes = lazy(() => import("@/pages/views/ViewRoutes").then((m) => ({ default: m.ViewRoutes })));
const KnowledgeHub = lazy(() =>
  import("@/pages/knowledge/KnowledgeHub").then((m) => ({ default: m.KnowledgeHub })),
);
const MyPromptsPage = lazy(() =>
  import("@/pages/prompts/MyPromptsPage").then((m) => ({ default: m.MyPromptsPage })),
);
const PromptViewerPage = lazy(() =>
  import("@/pages/prompts/PromptViewerPage").then((m) => ({ default: m.PromptViewerPage })),
);
const PortalScriptRoutes = lazy(() => import("@/pages/scripts/ScriptRoutes").then((m) => ({ default: m.PortalScriptRoutes })));
const ProjectRoutes = lazy(() => import("@/pages/projects/ProjectRoutes").then((m) => ({ default: m.ProjectRoutes })));
const AllWorkPage = lazy(() => import("@/pages/attributes/AllWorkPage").then((m) => ({ default: m.AllWorkPage })));
const ApplicationRoutes = lazy(() => import("@/pages/applications/ApplicationRoutes").then((m) => ({ default: m.ApplicationRoutes })));
const AssetViewerPage = lazy(() =>
  import("@/pages/viewer/AssetViewerPage").then((m) => ({ default: m.AssetViewerPage })),
);
const CollectionsPage = lazy(() =>
  import("@/pages/collections/CollectionsPage").then((m) => ({ default: m.CollectionsPage })),
);
const CollectionViewerPage = lazy(() =>
  import("@/pages/collections/CollectionViewerPage").then((m) => ({ default: m.CollectionViewerPage })),
);
const CollectionEditorPage = lazy(() =>
  import("@/pages/collections/CollectionEditorPage").then((m) => ({ default: m.CollectionEditorPage })),
);
const ResourcesPage = lazy(() =>
  import("@/pages/resources/ResourcesPage").then((m) => ({ default: m.ResourcesPage })),
);
const PortalResourceViewer = lazy(() =>
  import("@/pages/resources/PortalResourceViewer").then((m) => ({
    default: m.PortalResourceViewer,
  })),
);
const ScratchTableRoutes = lazy(() =>
  import("@/pages/scratch-tables/ScratchTableRoutes").then((m) => ({
    default: m.ScratchTableRoutes,
  })),
);
const FeedbackPage = lazy(() =>
  import("@/pages/feedback/FeedbackPage").then((m) => ({ default: m.FeedbackPage })),
);
const ProfilePage = lazy(() => import("@/pages/profile/ProfilePage").then((m) => ({ default: m.ProfilePage })));
const UserSettingsPage = lazy(() =>
  import("@/pages/settings/UserSettingsPage").then((m) => ({ default: m.UserSettingsPage })),
);
// The operation browser (#1478). The same component serves the administrator's
// section, where its source is catalogs rather than the connections a caller
// reaches; `scope` is the whole of the difference.
const ApisPage = lazy(() =>
  import("@/pages/apis/ApisPage").then((m) => ({ default: m.ApisPage })),
);


import { ErrorBoundary } from "@/components/ErrorBoundary";
import { SectionIntro } from "@/components/patterns/SectionIntro";
import { AdminPages } from "./AdminPages";
import { AdminOnlyNotice, PageNotFound } from "./RouteFallbacks";
import { SectionGate } from "./SectionGate";
import {
  redirectFor,
  isAdminRoute,
  isCollapsingRoute,
  isInSection,
  isProjectsRoute,
  isKnownRoute,
  isResourceLibraryRoute,
  isResourceViewerRoute,
} from "@/lib/portalRoutes";
import { LoadingIndicator } from "@/components/LoadingIndicator";
import { confirmLeave } from "@/lib/navigationGuard";
import { currentBuildWatch } from "@/lib/buildWatch";
import { BuildNotice } from "./BuildNotice";
import { pageTitles } from "./pageTitles";
import { goBack as goBackTo, placeName, recordVisit, visitKind } from "@/lib/goBack";

// detailTitles names what a section's detail route is showing, keyed by the
// prefix such a route starts with. A table rather than a run of conditions:
// every entry is one prefix and one word, and the list grows with each section
// that gains a detail view.
const detailTitles: readonly { prefix: string; title: string }[] = [
  // An automation's page, named as the section is (#1912, #1933).
  { prefix: "/automations/templates/", title: "Template" },
  { prefix: "/automations/", title: "Automation" },
  // One application (#2411).
  { prefix: "/applications/", title: "Application" },
  // One project (#2892).
  { prefix: "/projects/", title: "Project" },
  // All work with one value of an attribute (#3156), which the title leaves out.
  { prefix: "/attributes/", title: "All work" },
  // One approval request, from the Inbox or its email (#2907).
  { prefix: "/approvals/", title: "Approval request" },
  { prefix: "/sites/", title: "Site" },
  { prefix: "/views/", title: "View" },
  { prefix: "/admin/automations/endpoints/", title: "Endpoint" },
  { prefix: "/admin/automations/", title: "Automation" },
  { prefix: "/admin/collections/", title: "Collection" },
  { prefix: "/admin/sessions/", title: "Session" },
  { prefix: "/activity/sessions/", title: "Session" },
  { prefix: "/admin/calls/", title: "Call" },
  { prefix: "/activity/calls/", title: "Call" },
  { prefix: "/resources/", title: "Resource" },
  { prefix: "/admin/resources/", title: "Resource" },
  { prefix: "/scratch-tables/", title: "Registered Table" },
  { prefix: "/admin/platform-feedback/", title: "Platform feedback" },
  { prefix: "/admin/secrets/", title: "Secret" },
  { prefix: "/admin/webhooks/", title: "Webhook Source" },
  // A settings section is the settings page, on one section (#2093).
  { prefix: "/admin/settings/", title: "Settings" },
];

// pageTitleFor resolves the header title for a route with no detail view of
// its own in the chain below: a section's own detail routes answer here rather
// than adding a branch to it.
//
// Browsing a resource library is a route under /resources that is not a detail
// view, so it is matched before the prefixes: a folder is the section, and
// heading it "Resource" would name one file (#1530).
function pageTitleFor(route: string): string {
  if (isResourceLibraryRoute(route)) return "Resources";
  // A route with a title of its own answers before a detail prefix it falls
  // under: /admin/automations/endpoints is a tab, not an automation (#2208).
  if (pageTitles[route]) return pageTitles[route];
  const detail = detailTitles.find((d) => route.startsWith(d.prefix));
  if (detail) return detail.title;
  return pageTitles[route] ?? "Assets";
}

/**
 * resolveTitle decides the header title from what the main area is showing.
 *
 * The two refusals answer first, because falling through to a section name for
 * either of them is what made a missing page read as an empty one (#1359). The
 * rest are the detail views that carry a title of their own; anything left is
 * a plain route and answers from pageTitleFor.
 */
function resolveTitle(v: {
  route: string;
  notFound: boolean;
  adminBlocked: boolean;
  assetViewer: boolean;
  collectionEdit: boolean;
  collectionView: boolean;
  promptView: boolean;
  knowledge: boolean;
}): string {
  if (v.notFound) return "Not found";
  if (v.adminBlocked) return "Access denied";
  if (v.assetViewer) return "Asset Viewer";
  if (v.collectionEdit) return "Edit Collection";
  if (v.collectionView) return "Collection";
  if (v.promptView) return "Prompt";
  if (v.knowledge) return "Knowledge";
  return pageTitleFor(v.route);
}

/** Placeholder held in the page area while a route's chunk loads. */
function PageLoading() {
  return (
    <div className="flex h-full items-center justify-center py-16">
      <LoadingIndicator />
    </div>
  );
}

/**
 * Shown when a page fails to render — in practice, when its chunk does not
 * arrive. Reloading is the fix when the cause is a deploy that moved the
 * chunk names out from under an open tab, so that is what it offers.
 */
function PageFailed() {
  return (
    <div className="flex h-full flex-col items-center justify-center gap-3 py-16 text-center">
      <p className="text-sm font-medium">This page could not be loaded.</p>
      <p className="max-w-md text-sm text-muted-foreground">
        If the platform was updated while this tab was open, reloading will pick up the new version.
        Everything else in the portal still works.
      </p>
      <button
        type="button"
        onClick={() => window.location.reload()}
        className="rounded-md border px-3 py-1.5 text-sm font-medium transition-colors hover:bg-accent"
      >
        Reload
      </button>
    </div>
  );
}

const SIDEBAR_STORAGE_KEY = "sidebar-collapsed";

/** Vite base path — must match vite.config.ts `base`. */
const BASE = import.meta.env.BASE_URL.replace(/\/+$/, "");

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

/**
 * leave decides what a navigation to target does: a replace (a redirect to
 * where the reader already is) always goes; a form with unsaved changes is
 * asked about first (#2093); and when the platform was upgraded while the page
 * was open, the destination is loaded in full, which fetches the new
 * index.html and runs the new build, once per new build (#2727).
 */
function leave(target: string, replace?: boolean): "go" | "stay" | "reloaded" {
  if (replace) return "go";
  if (!confirmLeave()) return "stay";
  if (currentBuildWatch().reloadOnNavigate()) {
    window.location.assign(target);
    return "reloaded";
  }
  return "go";
}

export function AppShell() {
  const [currentPath, setCurrentPath] = useState(readPath);
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const isMobile = useIsMobile();
  usePortalFavicon();
  // Reads the deployment's reference scheme, which every reference the
  // portal copies or shows is written under (#2776).
  useBranding();
  const [mobileSidebarOpen, setMobileSidebarOpen] = useState(false);

  // Sidebar collapsed state: auto-collapse on asset deep-link, otherwise restore from localStorage
  const initialPath = useRef(readPath()).current;
  const [sidebarCollapsed, setSidebarCollapsed] = useState(() => {
    if (isCollapsingRoute(initialPath)) return true;
    return localStorage.getItem(SIDEBAR_STORAGE_KEY) === "true";
  });
  // Track whether we auto-collapsed so we can restore on navigation away
  const autoCollapsed = useRef(isCollapsingRoute(initialPath));

  const toggleSidebar = useCallback(() => {
    setSidebarCollapsed((prev) => {
      const next = !prev;
      localStorage.setItem(SIDEBAR_STORAGE_KEY, String(next));
      autoCollapsed.current = false; // user explicitly toggled
      return next;
    });
  }, []);

  // Auto-collapse when entering asset routes, restore when leaving
  const prevPath = useRef(currentPath);
  useEffect(() => {
    if (prevPath.current === currentPath) return;
    const wasOnAsset = isCollapsingRoute(prevPath.current);
    const onAsset = isCollapsingRoute(currentPath);
    prevPath.current = currentPath;

    if (onAsset && !wasOnAsset && !sidebarCollapsed) {
      setSidebarCollapsed(true);
      autoCollapsed.current = true;
    } else if (!onAsset && wasOnAsset && autoCollapsed.current) {
      const stored = localStorage.getItem(SIDEBAR_STORAGE_KEY) === "true";
      setSidebarCollapsed(stored);
      autoCollapsed.current = false;
    }
  }, [currentPath, sidebarCollapsed]);

  // replace: true rewrites the current entry rather than pushing one, which is
  // what a canonical redirect needs: pushing would leave the redirecting path
  // behind, so Back would land on it and redirect forward again (#1359).
  const navigate = useCallback((path: string, opts?: { replace?: boolean }) => {
    const hashIdx = path.indexOf("#");
    const pathname = hashIdx >= 0 ? path.slice(0, hashIdx) : path;
    const hash = hashIdx >= 0 ? path.slice(hashIdx) : "";
    const target = BASE + pathname + hash;
    // A navigation to the URL already in the bar (re-selecting the open page,
    // cancelling a form that never changed the path) must not push a duplicate
    // history entry, which would make browser Back appear to do nothing. Sync the
    // in-memory path and stop. (#709)
    //
    // The comparison MUST include window.location.search: `target` carries the
    // query string (navigate splits only on "#", so a "?selected=..." stays in
    // pathname), but window.location.pathname does not. Omitting search would
    // make a navigate("/admin/tools") land as a false no-op whenever a
    // "?selected=..." deep link is active, so the Tools nav link could never
    // clear a deep-linked selection (issue #859).
    if (
      target ===
      window.location.pathname + window.location.search + window.location.hash
    ) {
      setCurrentPath(path);
      return;
    }
    if (leave(target, opts?.replace) !== "go") return;
    // Record the path we are leaving so a detail view can offer a wiki-style Back:
    // return to the previous knowledge page when that is where we came from, and
    // fall back to the section index otherwise (an asset viewer, a search result,
    // or a cold deep-link, where state is null on the initial entry). (#709)
    const from = readPath();
    setCurrentPath(path);
    // A tab's address change rewrites the entry rather than adding one, so
    // Back leaves a tabbed page (#3000); a replace stays the same visit; the
    // page left names itself (a project, a collection), else its section, for
    // the next page's "Back to ..." (#2992).
    recordVisit(target, from, visitKind(opts?.replace), () => placeName() ?? pageTitleFor(from.split("?")[0]!));
  }, []);

  /**
   * The way back from a detail page.
   *
   * When the reader arrived in-app, the previous history entry is where they
   * were — a library on the scope and the filters they left it on — and
   * returning to that entry is the only thing that restores them: a path
   * rebuilt here carries none of it, which is what sent a reader who opened a
   * resource from the Global tab back to My Resources (#1470).
   *
   * A page opened cold — a pasted address, a link in a second tab — has no
   * such entry, and `appNav` is what distinguishes the two: navigate() stamps
   * it on every entry it writes, and a fresh document load has no state at all.
   * Those fall back to the section index rather than leaving the app.
   */
  const goBack = useCallback((fallback: string) => goBackTo(navigate, fallback), [navigate]);

  useEffect(() => {
    const onPop = () => setCurrentPath(readPath());
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  const hashIdx = currentPath.indexOf("#");
  const initialTab = hashIdx >= 0 ? currentPath.slice(hashIdx + 1) : undefined;
  // route is the pathname only: strip the query string AND the hash (whichever
  // comes first). navigate() keeps a target's query string on currentPath so a
  // search-param deep link (e.g. /admin/tools?selected=x&tab=tryit) survives to
  // the page, but the page-selection matches below are exact (route === "/x"),
  // so an unstripped query string would fail every match. ToolsPage reads its
  // selection from window.location.search independently.
  const sepIdx = currentPath.search(/[?#]/);
  const route = sepIdx >= 0 ? currentPath.slice(0, sepIdx) : currentPath;

  // A path that names a surface which moved ("Shared With Me" folded into the
  // Assets scope filter; the three knowledge surfaces merged into one hub,
  // #661), or that carries a trailing slash, is sent to the one the reader
  // meant. That table lives in lib/portalRoutes so the redirects and the
  // recognition below cannot disagree about which paths are real (#1359).
  const redirectTo = redirectFor(currentPath);
  useEffect(() => {
    if (redirectTo) navigate(redirectTo, { replace: true });
  }, [redirectTo, navigate]);

  // Asset viewer routes
  const collectionAssetMatch = route.match(/^\/collections\/([^/]+)\/assets\/(.+)$/);
  const sharedAssetMatch = route.match(/^\/shared\/assets\/(.+)$/);
  const assetMatch = route.match(/^\/assets\/(.+)$/);
  const adminAssetMatch = route.match(/^\/admin\/assets\/(.+)$/);
  const promptViewMatch = route.match(/^\/prompts\/(.+)$/);
  const resourceViewMatch = isResourceViewerRoute(route) ? route.match(/\/([^/]+)$/) : null;
  const resourceLibraryRoute = route === "/resources" || route.startsWith("/resources/lib/");
  // Knowledge-page routes (#709): the page list and the URL-addressable page
  // detail. Both render the Knowledge hub focused on its Knowledge Pages sub-tab.
  const knowledgePageMatch = route.match(/^\/knowledge\/pages\/(.+)$/);
  const knowledgePagesList = route === "/knowledge/pages";
  // The Catalog route (#719), first-class like /knowledge/pages so it deep-links
  // and survives refresh. It is the one route for every catalog surface: Tables,
  // Glossary, Tags, Domains and Data products are inner tabs addressed in its
  // hash (#1194), so there is no /knowledge/tags.
  const catalogRoute = route === "/knowledge/catalog";
  const knowledgeRouteSub = knowledgePagesList || knowledgePageMatch
    ? "pages"
    : catalogRoute
      ? "catalog"
      : undefined;
  // Collection routes: /collections/:id and /collections/:id/edit
  const collectionEditMatch = route.match(/^\/collections\/([^/]+)\/edit$/);
  const collectionViewMatch = !collectionEditMatch && !collectionAssetMatch
    ? route.match(/^\/collections\/([^/]+)$/)
    : null;

  const adminRoute = isAdminRoute(route);
  // A path the switch below renders nothing for gets a page saying so (#1359).
  // A path being redirected is not one of those, or the render before the
  // effect lands would flash a refusal at somebody whose link works; and an
  // unknown path under /admin is not singled out for a non-admin, who gets the
  // notice every path in that section gets rather than an enumeration of which
  // administrator routes are real.
  const adminBlocked = adminRoute && !isAdmin;
  const notFound = !redirectTo && !isKnownRoute(route) && !adminBlocked;

  const title = resolveTitle({
    route,
    notFound,
    adminBlocked,
    assetViewer: !!(collectionAssetMatch || sharedAssetMatch || assetMatch || adminAssetMatch),
    collectionEdit: !!collectionEditMatch,
    collectionView: !!collectionViewMatch,
    promptView: !!promptViewMatch,
    knowledge: knowledgePagesList || !!knowledgePageMatch || catalogRoute,
  });

  return (
    // dvh, not vh: on a phone 100vh is the height with the browser's own
    // toolbars hidden, so the page's bottom sat under them (#2390). The side
    // insets keep the page off a landscape phone's notch (viewport-fit=cover).
    <div className="flex h-dvh pr-[env(safe-area-inset-right)] pl-[env(safe-area-inset-left)]">
      {/* Desktop sidebar */}
      {!isMobile && (
        <Sidebar
          currentPath={currentPath}
          onNavigate={navigate}
          collapsed={sidebarCollapsed}
          onToggleCollapse={toggleSidebar}
        />
      )}

      {isMobile && mobileSidebarOpen && (
        <MobileSidebarOverlay
          currentPath={currentPath}
          onNavigate={navigate}
          onClose={() => setMobileSidebarOpen(false)}
        />
      )}

      <div className="flex flex-1 flex-col overflow-hidden">
        <Header
          title={title}
          onMenuClick={isMobile ? () => setMobileSidebarOpen(true) : undefined}
        />
        <BuildNotice />
        <PageArea>
          <SectionIntro route={route} />
          {/* Two boundaries around the page area, both scoped to it so the
              sidebar and header stay painted and navigation still works. The
              Suspense one holds the space while the route's chunk arrives; the
              error one catches the chunk that never does, which would
              otherwise unmount the whole portal. It is reset by the route, so
              navigating away from a broken page clears it. */}
          <ErrorBoundary resetKey={route} fallback={<PageFailed />} reloadOnChunkError>
          <Suspense fallback={<PageLoading />}>
          {notFound && <PageNotFound route={route} onNavigate={navigate} />}
          <SectionGate route={route} adminRoute={adminRoute}>

          {/* Portal routes — everyone */}
          {!adminRoute && isInSection(route, "/activity") && (
            <ActivityRoutes route={route} onNavigate={navigate} />
          )}
          {!adminRoute && route === "/" && <HomePage onNavigate={navigate} />}
          {!adminRoute && route === "/assets" && (
            <MyAssetsPage onNavigate={navigate} />
          )}
          {!adminRoute && route === "/unused" && <UnusedPage onNavigate={navigate} />}
          {!adminRoute && route === "/duplicates" && <DuplicatesPage onNavigate={navigate} />}
          {!adminRoute && route === "/trash" && <TrashPage onNavigate={navigate} />}
          {!adminRoute && isInSection(route, "/views") && <ViewRoutes route={route} onNavigate={navigate} />}
          {!adminRoute && route === "/collections" && (
            <CollectionsPage onNavigate={navigate} />
          )}
          {collectionViewMatch && (
            <CollectionViewerPage
              collectionId={collectionViewMatch[1]!}
              onNavigate={navigate}
              onBack={() => goBack("/collections")}
            />
          )}
          {collectionEditMatch && (
            <CollectionEditorPage
              collectionId={collectionEditMatch[1]!}
              onBack={() => goBack(`/collections/${collectionEditMatch[1]!}`)}
              onNavigate={navigate}
            />
          )}
          {!adminRoute && resourceLibraryRoute && (
            <ResourcesPage location={currentPath} onNavigate={navigate} />
          )}
          {!adminRoute && resourceViewMatch && (
            <PortalResourceViewer
              resourceId={resourceViewMatch[1]!}
              navigate={navigate}
              goBack={goBack}
            />
          )}
          {!adminRoute && isInSection(route, "/scratch-tables") && (
            <ScratchTableRoutes route={route} onNavigate={navigate} onBack={goBack} />
          )}
          {!adminRoute && route === "/apis" && <ApisPage scope="portal" />}
          {!adminRoute && route === "/feedback" && <FeedbackPage onNavigate={navigate} />}
          {!adminRoute && route === "/settings" && <UserSettingsPage onNavigate={navigate} />}
          {!adminRoute && route === "/profile" && <ProfilePage />}
          {!adminRoute &&
            (route === "/knowledge" ||
              knowledgePagesList ||
              knowledgePageMatch ||
              catalogRoute) && (
              <KnowledgeHub
                key={currentPath}
                initialTab={initialTab}
                initialPageId={knowledgePageMatch?.[1]}
                routeSub={knowledgeRouteSub}
                onNavigate={navigate}
              />
            )}
          {!adminRoute && route === "/prompts" && <MyPromptsPage onNavigate={navigate} />}
          {!adminRoute && promptViewMatch && (
            <PromptViewerPage
              promptId={promptViewMatch[1]!}
              onNavigate={navigate}
              onBack={() => goBack("/prompts")}
            />
          )}
          {!adminRoute && (isInSection(route, "/applications") || isInSection(route, "/sites") || isInSection(route, "/approvals")) && (
            <ApplicationRoutes route={route} onNavigate={navigate} />
          )}
          {!adminRoute && isProjectsRoute(route) && <ProjectRoutes route={route} location={currentPath} onNavigate={navigate} />}
          {!adminRoute && isInSection(route, "/attributes") && <AllWorkPage key={route} route={route} onNavigate={navigate} />}
          {!adminRoute && isInSection(route, "/automations") && (
            <PortalScriptRoutes route={route} onNavigate={navigate} />
          )}
          {collectionAssetMatch && (
            <AssetViewerPage assetId={collectionAssetMatch[2]!} onNavigate={navigate} onBack={() => goBack(`/collections/${collectionAssetMatch[1]!}`)} />
          )}
          {sharedAssetMatch && (
            <AssetViewerPage assetId={sharedAssetMatch[1]!} onNavigate={navigate} onBack={() => goBack("/assets")} />
          )}
          {assetMatch && (
            <AssetViewerPage assetId={assetMatch[1]!} onNavigate={navigate} onBack={() => goBack("/assets")} />
          )}

          {/* Admin routes — admin only (defense in depth) */}
          {adminRoute && !isAdmin && <AdminOnlyNotice />}
          {adminRoute && isAdmin && (
            <AdminPages
              route={route}
              currentPath={currentPath}
              initialTab={initialTab}
              adminAssetId={adminAssetMatch?.[1]}
              onNavigate={navigate}
              onBack={goBack}
            />
          )}
          </SectionGate>
          </Suspense>
          </ErrorBoundary>
        </PageArea>
      </div>

    </div>
  );
}
