import type { ReactNode } from "react";

// The pages only an administrator reaches. Split out of AppShell so the shell
// stays a shell: it resolves the path and paints the chrome, and each section
// owns the switch over its own routes.
//
// Every page is its own chunk, so this switch is also what decides which
// chunks an administrator's visit downloads — see the note on the shell's
// imports (#1351).
import { isInSection } from "@/lib/portalRoutes";
import { AssetsFrame } from "@/pages/assets/parts/AssetsFrame";
import { assetsTabOf } from "@/pages/assets/parts/assetsParts";
import { AutomationRoutes } from "@/pages/automations/AutomationRoutes";
import { lazyAdminPage } from "./lazyPage";
import { SettingsLoading } from "./PageStates";

// Admin pages (admin only)
// The resources page serves both sections; `admin` is what changes its scope.
const FilesPage = lazyAdminPage(() =>
  import("@/pages/resources/files/FilesPage").then((m) => ({
    default: m.FilesPage,
  })),
);
const FilePage = lazyAdminPage(() => import("@/pages/resources/file/FilePage").then((m) => ({ default: m.FilePage })));
const AllDomainsPage = lazyAdminPage(() => import("@/pages/sites/allDomains/AllDomainsPage").then((m) => ({ default: m.AllDomainsPage })));
const AdminAssetsPage = lazyAdminPage(() =>
  import("@/pages/assets/admin/AdminAssetsPage").then((m) => ({
    default: m.AdminAssetsPage,
  })),
);
const AdminCollectionsPage = lazyAdminPage(() => import("@/pages/assets/admin/AdminCollectionsPage").then((m) => ({ default: m.AdminCollectionsPage })));
const AssetPage = lazyAdminPage(() => import("@/pages/assets/page/AssetPage").then((m) => ({ default: m.AssetPage })));
const AdminCollectionRoutes = lazyAdminPage(() =>
  import("@/pages/assets/admin/AdminCollectionRoutes").then((m) => ({
    default: m.AdminCollectionRoutes,
  })),
);
const ToolRoutes = lazyAdminPage(() =>
  import("@/pages/tools/ToolRoutes").then((m) => ({ default: m.ToolRoutes })),
);
const DashboardPage = lazyAdminPage(() => import("@/pages/dashboard/DashboardPage").then((m) => ({ default: m.DashboardPage })));
const CallRoutes = lazyAdminPage(() =>
  import("@/pages/calls/CallRoutes").then((m) => ({ default: m.CallRoutes })),
);
const SessionRoutes = lazyAdminPage(() =>
  import("@/pages/sessions/SessionRoutes").then((m) => ({
    default: m.SessionRoutes,
  })),
);
const PlatformTextPage = lazyAdminPage(() => import("@/pages/platform-texts/PlatformTextPage").then((m) => ({ default: m.PlatformTextPage })));
const CatalogRoutes = lazyAdminPage(() =>
  import("@/pages/api-catalogs/CatalogRoutes").then((m) => ({ default: m.CatalogRoutes })),
);
// The operation browser serves both sections; `scope` is what changes its
// source, from the connections a caller reaches to the catalogs that exist.
const ApisPage = lazyAdminPage(() =>
  import("@/pages/apis/ApisPage").then((m) => ({ default: m.ApisPage })),
);
// The operations of the portal itself, for people who write programs (#3460).
const ApiReferencePage = lazyAdminPage(() =>
  import("@/pages/apis/reference/ApiReferencePage").then((m) => ({
    default: m.ApiReferencePage,
  })),
);
const ConnectionRoutes = lazyAdminPage(() =>
  import("@/pages/connections/ConnectionRoutes").then((m) => ({
    default: m.ConnectionRoutes,
  })),
);
const PersonaRoutes = lazyAdminPage(() => import("@/pages/personas/PersonaRoutes").then((m) => ({ default: m.PersonaRoutes })));
const AdminPromptRoutes = lazyAdminPage(() => import("@/pages/prompts/PromptRoutes").then((m) => ({ default: m.AdminPromptRoutes })));
const PlatformFeedbackPage = lazyAdminPage(() =>
  import("@/pages/platform-feedback/PlatformFeedbackPage").then((m) => ({
    default: m.PlatformFeedbackPage,
  })),
);
const OAuthClientsPage = lazyAdminPage(() =>
  import("@/pages/oauth-clients/OAuthClientsPage").then((m) => ({
    default: m.OAuthClientsPage,
  })),
);
const AdminSecretRoutes = lazyAdminPage(() =>
  import("@/pages/secrets/AdminSecretRoutes").then((m) => ({
    default: m.AdminSecretRoutes,
  })),
);
const WebhookRoutes = lazyAdminPage(() =>
  import("@/pages/webhooks/WebhookRoutes").then((m) => ({
    default: m.WebhookRoutes,
  })),
);
const StoragePage = lazyAdminPage(() =>
  import("@/pages/storage/StoragePage").then((m) => ({ default: m.StoragePage })),
);
const TagsPage = lazyAdminPage(() => import("@/pages/assets/admin/tags/TagsPage").then((m) => ({ default: m.TagsPage })));
const KeysPage = lazyAdminPage(() =>
  import("@/pages/keys/KeysPage").then((m) => ({ default: m.KeysPage })),
);
const UserRoutes = lazyAdminPage(() =>
  import("@/pages/users/UserRoutes").then((m) => ({
    default: m.UserRoutes,
  })),
);
const ChangeLogPage = lazyAdminPage(() =>
  import("@/pages/changelog/ChangeLogPage").then((m) => ({
    default: m.ChangeLogPage,
  })),
);
const CatalogPages = lazyAdminPage(() => import("@/pages/catalog/CatalogPages").then((m) => ({ default: m.CatalogPages })));
const SettingsPage = lazyAdminPage(() => import("@/pages/settings/SettingsPage").then((m) => ({ default: m.SettingsPage })), SettingsLoading);

export interface AdminPagesProps {
  route: string;
  /** The full in-app path, used to remount a tabbed page on navigation. */
  currentPath: string;
  /** Asset id when the path addresses one, else undefined. */
  adminAssetId?: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
}

/**
 * The pages an administrator route resolves to exactly, keyed by path.
 *
 * A table rather than a run of conditions: the sections below already carry
 * the two shapes a condition is needed for — a detail route with an id in it,
 * and a section that owns a whole subtree — and everything else is a single
 * path naming a single page. A Map rather than an object because the key comes
 * off the address bar, and an object would answer "/constructor" out of its
 * prototype.
 */
const EXACT_PAGES: ReadonlyMap<string, (p: PageContext) => ReactNode> = new Map(
  [
    // The Dashboard answers at both names; its other tabs are under the second.
    ["/admin", dashboard],
    [
      "/admin/domains",
      (p: PageContext) => <AllDomainsPage currentPath={p.currentPath} onNavigate={p.navigate} />,
    ],
    ["/admin/description", (p: PageContext) => <PlatformTextPage name="description" onNavigate={p.navigate} />],
    ["/admin/agent-instructions", (p: PageContext) => <PlatformTextPage name="instructions" onNavigate={p.navigate} />],
    ["/admin/apis", (p: PageContext) => <ApisPage scope="admin" currentPath={p.currentPath} onNavigate={p.navigate} />],
    ["/admin/keys", (p: PageContext) => <KeysPage currentPath={p.currentPath} onNavigate={p.navigate} />],
    ["/admin/oauth-clients", (p: PageContext) => <OAuthClientsPage currentPath={p.currentPath} onNavigate={p.navigate} />],
    ["/admin/changelog", (p: PageContext) => <ChangeLogPage currentPath={p.currentPath} onNavigate={p.navigate} />],
    [
      "/admin/storage",
      (p: PageContext) => <StoragePage onNavigate={p.navigate} />,
    ],
    ["/admin/tags", (p: PageContext) => <TagsPage currentPath={p.currentPath} onNavigate={p.navigate} />],
  ],
);

/**
 * Which of the two resource surfaces a route names, if either.
 *
 * A resource id is exactly one segment and never "lib", which is what the
 * library's browse routes start with (#1530), so the two shapes are disjoint
 * and neither can shadow the other.
 */
function adminResourceRoute(route: string): {
  viewing?: string;
  browsing: boolean;
} {
  // The root and every folder mount the page in one place, so moving between
  // folders keeps the tree, the selection and the Back/Forward history (#1872).
  if (
    route === "/admin/resources" ||
    route.startsWith("/admin/resources/lib/")
  ) {
    return { browsing: true };
  }
  const id = route.match(/^\/admin\/resources\/([^/]+)$/)?.[1];
  return { viewing: id === "lib" ? undefined : id, browsing: false };
}

/** What an entry in EXACT_PAGES may read. */
interface PageContext {
  currentPath: string;
  navigate: (path: string, opts?: { replace?: boolean }) => void;
}

function dashboard(p: PageContext) {
  return <DashboardPage currentPath={p.currentPath} onNavigate={p.navigate} />;
}

/** Sections that each read their own part of the address. */
const SECTIONS: [at: string, page: (route: string, p: PageContext) => ReactNode][] = [
  ["/admin/audit", (_route, p) => dashboard(p)],
  ["/admin/catalog", (route, p) => <CatalogPages route={route} currentPath={p.currentPath} onNavigate={p.navigate} />],
  ["/admin/tools", (route, p) => <ToolRoutes route={route} currentPath={p.currentPath} onNavigate={p.navigate} />],
  ["/admin/users", (route, p) => <UserRoutes route={route} currentPath={p.currentPath} onNavigate={p.navigate} />],
  ["/admin/prompts", (route, p) => <AdminPromptRoutes route={route} currentPath={p.currentPath} onNavigate={p.navigate} />],
  ["/admin/personas", (route, p) => <PersonaRoutes route={route} currentPath={p.currentPath} onNavigate={p.navigate} />],
  ["/admin/connections", (route, p) => <ConnectionRoutes route={route} currentPath={p.currentPath} onNavigate={p.navigate} />],
  ["/admin/api-catalogs", (route, p) => <CatalogRoutes route={route} currentPath={p.currentPath} onNavigate={p.navigate} />],
  ["/admin/automations", (route, p) => <AutomationRoutes route={route} currentPath={p.currentPath} onNavigate={p.navigate} />],
];

export function AdminPages({
  route,
  currentPath,
  adminAssetId,
  onNavigate: navigate,
}: AdminPagesProps) {
  const ctx: PageContext = { currentPath, navigate };
  // One resource, or the library it was opened from, in the section that
  // carries authority over every uploader's.
  const resource = adminResourceRoute(route);
  // The two lists are drawn in one place, so that the title and the tabs stay when the other is opened.
  const tab = assetsTabOf(route, true);
  if (tab) {
    const List = tab === "assets" ? AdminAssetsPage : AdminCollectionsPage;
    return <AssetsFrame tab={tab} admin onNavigate={navigate}><List currentPath={currentPath} onNavigate={navigate} /></AssetsFrame>;
  }
  return (
    <>
      {EXACT_PAGES.get(route)?.(ctx)}
      {resource.browsing && (
        <FilesPage base="/admin/resources" currentPath={currentPath} onNavigate={navigate} />
      )}
      {adminAssetId && (
        <AssetPage key={adminAssetId} admin id={adminAssetId} currentPath={currentPath} onNavigate={navigate} />
      )}
      {resource.viewing && (
        <FilePage key={resource.viewing} base="/admin/resources" id={resource.viewing} currentPath={currentPath} onNavigate={navigate} />
      )}
      <SubtreeSections route={route} currentPath={currentPath} navigate={navigate} />
      {SECTIONS.find(([at]) => isInSection(route, at))?.[1](route, ctx)}
    </>
  );
}

// SubtreeSections are the sections that own a subtree and match inside it.
// Each is guarded here so mounting one does not fetch the others (#1351).
function SubtreeSections({
  route,
  currentPath,
  navigate,
}: {
  route: string;
  currentPath: string;
  navigate: AdminPagesProps["onNavigate"];
}) {
  return (
    <>
      {isInSection(route, "/admin/api-reference") && <ApiReferencePage currentPath={currentPath} onNavigate={navigate} />}
      {isInSection(route, "/admin/collections") && (
        <AdminCollectionRoutes route={route} currentPath={currentPath} onNavigate={navigate} />
      )}
      {isInSection(route, "/admin/sessions") && (
        <SessionRoutes route={route} currentPath={currentPath} onNavigate={navigate} />
      )}
      {isInSection(route, "/admin/calls") && (
        <CallRoutes route={route} currentPath={currentPath} onNavigate={navigate} />
      )}
      {isInSection(route, "/admin/platform-feedback") && (
        <PlatformFeedbackPage route={route} currentPath={currentPath} onNavigate={navigate} />
      )}
      {isInSection(route, "/admin/secrets") && (
        <AdminSecretRoutes route={route} currentPath={currentPath} onNavigate={navigate} />
      )}
      {isInSection(route, "/admin/settings") && (
        <SettingsPage route={currentPath} onNavigate={navigate} />
      )}
      {isInSection(route, "/admin/webhooks") && (
        <WebhookRoutes route={route} currentPath={currentPath} onNavigate={navigate} />
      )}
    </>
  );
}
