import { Fragment, lazy, type ReactNode } from "react";
import { isInSection, isProjectsRoute, isResourceViewerRoute } from "@/lib/portalRoutes";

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
const SearchPage = lazy(() => import("@/pages/search/SearchPage").then((m) => ({ default: m.SearchPage })));

interface Shown {
  route: string;
  /** The route with its query and hash. */
  currentPath: string;
  /** The tab an address names in its hash. */
  initialTab: string | undefined;
  navigate: (path: string, opts?: { replace?: boolean }) => void;
  goBack: (fallback: string) => void;
}

interface PortalPage {
  /** The routes it answers for. What a pattern finds in the address is passed on. */
  at: string | RegExp | ((route: string) => boolean);
  draw: (shown: Shown, found: string[]) => ReactNode;
}

const under = (...sections: string[]) => (route: string) => sections.some((s) => isInSection(route, s));

const knowledge = (routeSub: "pages" | "catalog" | undefined): PortalPage["draw"] =>
  function Knowledge(s, [pageId]) {
    return <KnowledgeHub key={s.currentPath} initialTab={s.initialTab} initialPageId={pageId} routeSub={routeSub} onNavigate={s.navigate} />;
  };

/** Every address outside administration, and its page. The first that answers is drawn. */
const PAGES: PortalPage[] = [
  { at: "/", draw: (s) => <HomePage onNavigate={s.navigate} /> },
  { at: "/search", draw: (s) => <SearchPage location={s.currentPath} onNavigate={s.navigate} /> },
  { at: under("/activity"), draw: (s) => <ActivityRoutes route={s.route} onNavigate={s.navigate} /> },
  { at: "/assets", draw: (s) => <MyAssetsPage onNavigate={s.navigate} /> },
  { at: "/unused", draw: (s) => <UnusedPage onNavigate={s.navigate} /> },
  { at: "/duplicates", draw: (s) => <DuplicatesPage onNavigate={s.navigate} /> },
  { at: "/trash", draw: (s) => <TrashPage onNavigate={s.navigate} /> },
  { at: under("/views"), draw: (s) => <ViewRoutes route={s.route} onNavigate={s.navigate} /> },
  { at: "/collections", draw: (s) => <CollectionsPage onNavigate={s.navigate} /> },
  {
    at: /^\/collections\/([^/]+)\/edit$/,
    draw: (s, [id]) => <CollectionEditorPage collectionId={id!} onBack={() => s.goBack(`/collections/${id}`)} onNavigate={s.navigate} />,
  },
  {
    at: /^\/collections\/([^/]+)\/assets\/(.+)$/,
    draw: (s, [collection, id]) => <AssetViewerPage assetId={id!} onNavigate={s.navigate} onBack={() => s.goBack(`/collections/${collection}`)} />,
  },
  {
    at: /^\/collections\/([^/]+)$/,
    draw: (s, [id]) => <CollectionViewerPage collectionId={id!} onNavigate={s.navigate} onBack={() => s.goBack("/collections")} />,
  },
  { at: /^\/shared\/assets\/(.+)$/, draw: (s, [id]) => <AssetViewerPage assetId={id!} onNavigate={s.navigate} onBack={() => s.goBack("/assets")} /> },
  { at: /^\/assets\/(.+)$/, draw: (s, [id]) => <AssetViewerPage assetId={id!} onNavigate={s.navigate} onBack={() => s.goBack("/assets")} /> },
  { at: (route) => route === "/resources" || route.startsWith("/resources/lib/"), draw: (s) => <ResourcesPage location={s.currentPath} onNavigate={s.navigate} /> },
  { at: isResourceViewerRoute, draw: (s) => <PortalResourceViewer resourceId={s.route.slice(s.route.lastIndexOf("/") + 1)} navigate={s.navigate} goBack={s.goBack} /> },
  { at: under("/scratch-tables"), draw: (s) => <ScratchTableRoutes route={s.route} onNavigate={s.navigate} onBack={s.goBack} /> },
  { at: "/apis", draw: () => <ApisPage scope="portal" /> },
  { at: "/feedback", draw: (s) => <FeedbackPage onNavigate={s.navigate} /> },
  { at: "/settings", draw: (s) => <UserSettingsPage onNavigate={s.navigate} /> },
  { at: "/profile", draw: () => <ProfilePage /> },
  // The page list and each page (#709), and the catalog (#719), are addresses
  // of their own on the Knowledge page. The catalog's tabs are in its hash.
  { at: "/knowledge", draw: knowledge(undefined) },
  { at: /^\/knowledge\/pages(?:\/(.+))?$/, draw: knowledge("pages") },
  { at: "/knowledge/catalog", draw: knowledge("catalog") },
  { at: "/prompts", draw: (s) => <MyPromptsPage onNavigate={s.navigate} /> },
  { at: /^\/prompts\/(.+)$/, draw: (s, [id]) => <PromptViewerPage promptId={id!} onNavigate={s.navigate} onBack={() => s.goBack("/prompts")} /> },
  { at: under("/applications", "/sites", "/approvals"), draw: (s) => <ApplicationRoutes route={s.route} onNavigate={s.navigate} /> },
  { at: isProjectsRoute, draw: (s) => <ProjectRoutes route={s.route} location={s.currentPath} onNavigate={s.navigate} /> },
  { at: under("/attributes"), draw: (s) => <AllWorkPage key={s.route} route={s.route} onNavigate={s.navigate} /> },
  { at: under("/automations"), draw: (s) => <PortalScriptRoutes route={s.route} onNavigate={s.navigate} /> },
];

/** What a page finds in a route, or null when it does not answer for it. */
function found(page: PortalPage, route: string): string[] | null {
  if (typeof page.at === "string") return page.at === route ? [] : null;
  if (typeof page.at === "function") return page.at(route) ? [] : null;
  return page.at.exec(route)?.slice(1) ?? null;
}

/** PortalPages draws the page of a portal route: every address outside administration. */
export function PortalPages(shown: Shown) {
  for (const [i, page] of PAGES.entries()) {
    const parts = found(page, shown.route);
    // Its own key, so one page never carries what it held into another.
    if (parts) return <Fragment key={i}>{page.draw(shown, parts)}</Fragment>;
  }
  return null;
}
