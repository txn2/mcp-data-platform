import { Fragment, type ReactNode } from "react";
import { isInSection, isResourceViewerRoute } from "@/lib/portalRoutes";
import { AssetsFrame } from "@/pages/assets/parts/AssetsFrame";
import { assetsTabOf } from "@/pages/assets/parts/assetsParts";
import { AutomationRoutes } from "@/pages/automations/AutomationRoutes";
import { KnowledgeRoutes } from "@/pages/knowledge/KnowledgeRoutes";
import { lazyPage } from "./lazyPage";

// Every page below is its own chunk. The shell used to import all of them
// statically, which put the whole portal — CodeMirror, the chart library, the
// diagram engine and thirty pages — into one 3.1 MB script that a cold cache
// had to download and evaluate before it could paint anything, on every route
// including the login screen (#1351). Now a visit fetches the shell and the
// one page it landed on.
//
// Each page keeps its named export, so it stays importable by name from its
// tests; lazyPage() is given the {default} shape it wants at this call site, which
// also preserves each page's prop types.

// Portal pages (everyone)
const ActivityRoutes = lazyPage(() =>
  import("@/pages/activity/ActivityRoutes").then((m) => ({ default: m.ActivityRoutes })),
);
const AssetsPage = lazyPage(() => import("@/pages/assets/list/AssetsPage").then((m) => ({ default: m.AssetsPage })));
// Home and the tidying views (#2504, #2509).
const HomePage = lazyPage(() => import("@/pages/home/HomePage").then((m) => ({ default: m.HomePage })));
const TrashPage = lazyPage(() => import("@/pages/assets/tidy/TrashPage").then((m) => ({ default: m.TrashPage })));
const UnusedPage = lazyPage(() => import("@/pages/assets/tidy/UnusedPage").then((m) => ({ default: m.UnusedPage })));
const DuplicatesPage = lazyPage(() => import("@/pages/assets/tidy/DuplicatesPage").then((m) => ({ default: m.DuplicatesPage })));
const ViewsPage = lazyPage(() => import("@/pages/assets/views/ViewsPage").then((m) => ({ default: m.ViewsPage })));
const ViewPage = lazyPage(() => import("@/pages/assets/views/ViewPage").then((m) => ({ default: m.ViewPage })));
const PromptRoutes = lazyPage(() => import("@/pages/prompts/PromptRoutes").then((m) => ({ default: m.PromptRoutes })));
const ProjectRoutes = lazyPage(() => import("@/pages/projects/ProjectRoutes").then((m) => ({ default: m.ProjectRoutes })));
const ValuePage = lazyPage(() => import("@/pages/attributes/ValuePage").then((m) => ({ default: m.ValuePage })));
const ApplicationRoutes = lazyPage(() => import("@/pages/applications/ApplicationRoutes").then((m) => ({ default: m.ApplicationRoutes })));
const AssetPage = lazyPage(() => import("@/pages/assets/page/AssetPage").then((m) => ({ default: m.AssetPage })));
const AssetInCollection = lazyPage(() => import("@/pages/assets/page/AssetInCollection").then((m) => ({ default: m.AssetInCollection })));
const CollectionsPage = lazyPage(() => import("@/pages/assets/collections/CollectionsPage").then((m) => ({ default: m.CollectionsPage })));
const CollectionPage = lazyPage(() => import("@/pages/assets/collections/CollectionPage").then((m) => ({ default: m.CollectionPage })));
const CollectionEditor = lazyPage(() => import("@/pages/assets/collections/editor/CollectionEditor").then((m) => ({ default: m.CollectionEditor })));
const FilesPage = lazyPage(() =>
  import("@/pages/resources/files/FilesPage").then((m) => ({ default: m.FilesPage })),
);
const FilePage = lazyPage(() => import("@/pages/resources/file/FilePage").then((m) => ({ default: m.FilePage })));
const ScratchTableRoutes = lazyPage(() =>
  import("@/pages/scratch-tables/ScratchTableRoutes").then((m) => ({
    default: m.ScratchTableRoutes,
  })),
);
const InboxPage = lazyPage(() => import("@/pages/inbox/InboxPage").then((m) => ({ default: m.InboxPage })));
const ChatPage = lazyPage(() => import("@/pages/chat/ChatPage").then((m) => ({ default: m.ChatPage })));
const WorkPage = lazyPage(() => import("@/pages/work/WorkPage").then((m) => ({ default: m.WorkPage })));
const ProfilePage = lazyPage(() => import("@/pages/profile/ProfilePage").then((m) => ({ default: m.ProfilePage })));
const YourSettingsPage = lazyPage(() => import("@/pages/your-settings/YourSettingsPage").then((m) => ({ default: m.YourSettingsPage })));
// The operation browser (#1478). The same component serves the administrator's
// section, where its source is catalogs rather than the connections a caller
// reaches; `scope` is the whole of the difference.
const ApisPage = lazyPage(() =>
  import("@/pages/apis/ApisPage").then((m) => ({ default: m.ApisPage })),
);
const SiteRoutes = lazyPage(() => import("@/pages/sites/SiteRoutes").then((m) => ({ default: m.SiteRoutes })));
const SearchPage = lazyPage(() => import("@/pages/search/SearchPage").then((m) => ({ default: m.SearchPage })));

interface Shown {
  route: string;
  /** The route with its query and hash. */
  currentPath: string;
  navigate: (path: string, opts?: { replace?: boolean }) => void;
  goBack: (fallback: string) => void;
}

const ASSET_LISTS = { assets: AssetsPage, collections: CollectionsPage, views: ViewsPage, unused: UnusedPage, duplicates: DuplicatesPage, trash: TrashPage };

function AssetLists({ route, currentPath, navigate }: Shown) {
  const tab = assetsTabOf(route)!;
  const List = ASSET_LISTS[tab];
  return <AssetsFrame tab={tab} onNavigate={navigate}><List currentPath={currentPath} onNavigate={navigate} /></AssetsFrame>;
}

interface PortalPage {
  /** The routes it answers for. What a pattern finds in the address is passed on. */
  at: string | RegExp | ((route: string) => boolean);
  draw: (shown: Shown, found: string[]) => ReactNode;
}

const under = (...sections: string[]) => (route: string) => sections.some((s) => isInSection(route, s));

/** Every address outside administration, and its page. The first that answers is drawn. */
const SHARED = { name: "Shared with me", path: "/assets?f.scope=shared" };

const PAGES: PortalPage[] = [
  { at: "/", draw: (s) => <HomePage onNavigate={s.navigate} /> },
  { at: "/search", draw: (s) => <SearchPage location={s.currentPath} onNavigate={s.navigate} /> },
  { at: under("/activity"), draw: (s) => <ActivityRoutes route={s.route} currentPath={s.currentPath} onNavigate={s.navigate} /> },
  // The lists of Assets are one entry, so that the title and the tabs stay when another is opened.
  { at: (route) => assetsTabOf(route) !== undefined, draw: (s) => <AssetLists {...s} /> },
  { at: /^\/views\/([^/]+)$/, draw: (s, [id]) => <ViewPage id={decodeURIComponent(id!)} currentPath={s.currentPath} onNavigate={s.navigate} /> },
  {
    at: /^\/collections\/([^/]+)\/edit$/,
    draw: (s, [id]) => <CollectionEditor key={id} id={decodeURIComponent(id!)} onNavigate={s.navigate} />,
  },
  {
    at: /^\/collections\/([^/]+)\/assets\/(.+)$/,
    draw: (s, [collection, id]) => <AssetInCollection collection={decodeURIComponent(collection!)} id={decodeURIComponent(id!)} currentPath={s.currentPath} onNavigate={s.navigate} />,
  },
  {
    at: /^\/collections\/([^/]+)$/,
    draw: (s, [id]) => <CollectionPage id={decodeURIComponent(id!)} onNavigate={s.navigate} />,
  },
  { at: /^\/shared\/assets\/(.+)$/, draw: (s, [id]) => <AssetPage key={id} id={decodeURIComponent(id!)} within={SHARED} currentPath={s.currentPath} onNavigate={s.navigate} /> },
  { at: /^\/assets\/(.+)$/, draw: (s, [id]) => <AssetPage key={id} id={decodeURIComponent(id!)} currentPath={s.currentPath} onNavigate={s.navigate} /> },
  { at: (route) => route === "/resources" || route.startsWith("/resources/lib/"), draw: (s) => <FilesPage currentPath={s.currentPath} onNavigate={s.navigate} /> },
  { at: isResourceViewerRoute, draw: (s) => <FilePage key={s.route} id={decodeURIComponent(s.route.slice(s.route.lastIndexOf("/") + 1))} currentPath={s.currentPath} onNavigate={s.navigate} /> },
  { at: under("/scratch-tables"), draw: (s) => <ScratchTableRoutes route={s.route} currentPath={s.currentPath} onNavigate={s.navigate} /> },
  { at: "/apis", draw: (s) => <ApisPage currentPath={s.currentPath} onNavigate={s.navigate} /> },
  { at: "/feedback", draw: (s) => <InboxPage currentPath={s.currentPath} onNavigate={s.navigate} /> },
  { at: under("/chat"), draw: (s) => <ChatPage route={s.route} currentPath={s.currentPath} onNavigate={s.navigate} /> },
  { at: "/work", draw: (s) => <WorkPage currentPath={s.currentPath} onNavigate={s.navigate} /> },
  { at: "/settings", draw: (s) => <YourSettingsPage onNavigate={s.navigate} /> },
  { at: "/profile", draw: (s) => <ProfilePage onNavigate={s.navigate} /> },
  // The page list and each page (#709), and the catalog (#719), are addresses
  // of their own on the Knowledge page. The catalog's tabs are in its hash.
  { at: under("/knowledge"), draw: (s) => <KnowledgeRoutes route={s.route} currentPath={s.currentPath} onNavigate={s.navigate} /> },
  { at: under("/prompts"), draw: (s) => <PromptRoutes route={s.route} currentPath={s.currentPath} onNavigate={s.navigate} /> },
  { at: under("/sites"), draw: (s) => <SiteRoutes route={s.route} location={s.currentPath} onNavigate={s.navigate} /> },
  { at: under("/applications", "/approvals"), draw: (s) => <ApplicationRoutes route={s.route} currentPath={s.currentPath} onNavigate={s.navigate} /> },
  { at: under("/projects"), draw: (s) => <ProjectRoutes route={s.route} location={s.currentPath} onNavigate={s.navigate} /> },
  { at: under("/attributes"), draw: (s) => <ValuePage key={s.route} route={s.route} location={s.currentPath} onNavigate={s.navigate} /> },
  { at: under("/automations"), draw: (s) => <AutomationRoutes route={s.route} currentPath={s.currentPath} onNavigate={s.navigate} /> },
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
