import { lazy, type ReactNode } from "react";

// The pages only an administrator reaches. Split out of AppShell so the shell
// stays a shell: it resolves the path and paints the chrome, and each section
// owns the switch over its own routes.
//
// Every page is its own chunk, so this switch is also what decides which
// chunks an administrator's visit downloads — see the note on the shell's
// imports (#1351).
import { isInSection } from "@/lib/portalRoutes";
import { folderAddress } from "@/pages/resources/parts/libraryUrl";

// Admin pages (admin only)
// The resources page serves both sections; `admin` is what changes its scope.
const ResourcesPage = lazy(() =>
  import("@/pages/resources/ResourcesPage").then((m) => ({
    default: m.ResourcesPage,
  })),
);
const ResourceViewerPage = lazy(() =>
  import("@/pages/resources/ResourceViewerPage").then((m) => ({
    default: m.ResourceViewerPage,
  })),
);
const AdminDomainsPage = lazy(() =>
  import("@/pages/sites/AdminDomainsPage").then((m) => ({
    default: m.AdminDomainsPage,
  })),
);
const AdminAssetsPage = lazy(() =>
  import("@/pages/assets/AdminAssetsPage").then((m) => ({
    default: m.AdminAssetsPage,
  })),
);
const AdminAssetViewerPage = lazy(() =>
  import("@/pages/viewer/AdminAssetViewerPage").then((m) => ({
    default: m.AdminAssetViewerPage,
  })),
);
const AdminCollectionRoutes = lazy(() =>
  import("@/pages/collections/AdminCollectionRoutes").then((m) => ({
    default: m.AdminCollectionRoutes,
  })),
);
const ToolsPage = lazy(() =>
  import("@/pages/tools/ToolsPage").then((m) => ({ default: m.ToolsPage })),
);
const AuditLogPage = lazy(() =>
  import("@/pages/audit/AuditLogPage").then((m) => ({
    default: m.AuditLogPage,
  })),
);
const CallRoutes = lazy(() =>
  import("@/pages/calls/CallRoutes").then((m) => ({ default: m.CallRoutes })),
);
const SessionRoutes = lazy(() =>
  import("@/pages/sessions/SessionRoutes").then((m) => ({
    default: m.SessionRoutes,
  })),
);
const ConfigEditorPage = lazy(() =>
  import("@/pages/settings/ConfigEditorPage").then((m) => ({
    default: m.ConfigEditorPage,
  })),
);
const CatalogsPanel = lazy(() =>
  import("@/pages/settings/CatalogsPanel").then((m) => ({
    default: m.CatalogsPanel,
  })),
);
// The operation browser serves both sections; `scope` is what changes its
// source, from the connections a caller reaches to the catalogs that exist.
const ApisPage = lazy(() =>
  import("@/pages/apis/ApisPage").then((m) => ({ default: m.ApisPage })),
);
// The platform's own REST surface (#1742). Its own chunk carries ReDoc, which
// is the heaviest dependency in the bundle, so nothing downloads it until an
// administrator opens this page.
const ApiReferencePage = lazy(() =>
  import("@/pages/api-reference/ApiReferencePage").then((m) => ({
    default: m.ApiReferencePage,
  })),
);
const ConnectionsPanel = lazy(() =>
  import("@/pages/settings/ConnectionsPanel").then((m) => ({
    default: m.ConnectionsPanel,
  })),
);
const PersonasPanel = lazy(() =>
  import("@/pages/settings/PersonasPanel").then((m) => ({
    default: m.PersonasPanel,
  })),
);
const AdminPromptsPage = lazy(() =>
  import("@/pages/prompts/AdminPromptsPage").then((m) => ({
    default: m.AdminPromptsPage,
  })),
);
const AdminScriptRoutes = lazy(() =>
  import("@/pages/scripts/AdminScriptRoutes").then((m) => ({
    default: m.AdminScriptRoutes,
  })),
);
const AdminPlatformFeedbackRoutes = lazy(() =>
  import("@/pages/platform-feedback/AdminPlatformFeedbackRoutes").then((m) => ({
    default: m.AdminPlatformFeedbackRoutes,
  })),
);
const OAuthClientsPage = lazy(() =>
  import("@/pages/oauth-clients/OAuthClientsPage").then((m) => ({
    default: m.OAuthClientsPage,
  })),
);
const AdminSecretRoutes = lazy(() =>
  import("@/pages/secrets/AdminSecretRoutes").then((m) => ({
    default: m.AdminSecretRoutes,
  })),
);
const AdminWebhookRoutes = lazy(() =>
  import("@/pages/webhooks/AdminWebhookRoutes").then((m) => ({
    default: m.AdminWebhookRoutes,
  })),
);
const StoragePage = lazy(() =>
  import("@/pages/storage/StoragePage").then((m) => ({ default: m.StoragePage })),
);
const AdminTagsPage = lazy(() =>
  import("@/pages/tags/AdminTagsPage").then((m) => ({ default: m.AdminTagsPage })),
);
const KeysPage = lazy(() =>
  import("@/pages/settings/KeysPage").then((m) => ({ default: m.KeysPage })),
);
const AdminUserRoutes = lazy(() =>
  import("@/pages/people/AdminUserRoutes").then((m) => ({
    default: m.AdminUserRoutes,
  })),
);
const ChangelogPage = lazy(() =>
  import("@/pages/settings/ChangelogPage").then((m) => ({
    default: m.ChangelogPage,
  })),
);
const CatalogPage = lazy(() => import("@/pages/catalog/CatalogPage").then((m) => ({ default: m.CatalogPage })));
const AdminSettingsPage = lazy(() =>
  import("@/pages/settings/AdminSettingsPage").then((m) => ({
    default: m.AdminSettingsPage,
  })),
);

export interface AdminPagesProps {
  route: string;
  /** The full in-app path, used to remount a tabbed page on navigation. */
  currentPath: string;
  /** Tab named in the path's hash, for the pages that have tabs. */
  initialTab?: string;
  /** Asset id when the path addresses one, else undefined. */
  adminAssetId?: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
  /** The shell's way back from a detail page: the entry the reader came from,
   * or the named section when this page was opened cold. */
  onBack: (fallback: string) => void;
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
    // The dashboard hosts the merged MCP / API Gateway / Events activity views
    // (it was a separate Audit Log page), and answers at both names.
    ["/admin", auditPage],
    ["/admin/audit", auditPage],
    [
      "/admin/assets",
      (p: PageContext) => <AdminAssetsPage onNavigate={p.navigate} />,
    ],
    [
      "/admin/tools",
      (p: PageContext) => (
        <ToolsPage key={p.currentPath} initialTab={p.initialTab} />
      ),
    ],
    [
      "/admin/domains",
      (p: PageContext) => <AdminDomainsPage onNavigate={p.navigate} />,
    ],
    [
      "/admin/description",
      () => (
        <ConfigEditorPage
          configKey="server.description"
          label="Description"
          description="Platform identity visible to MCP clients"
        />
      ),
    ],
    [
      "/admin/agent-instructions",
      () => (
        <ConfigEditorPage
          configKey="server.agent_instructions"
          label="Agent Instructions"
          description="Guidance for AI agents using this platform"
          showPlatformBaseline
          sizeBounded
        />
      ),
    ],
    ["/admin/api-catalogs", () => <CatalogsPanel />],
    ["/admin/apis", () => <ApisPage scope="admin" />],
    [
      "/admin/catalog",
      (p: PageContext) => (
        <CatalogPage key={p.currentPath} initialTab={p.initialTab} />
      ),
    ],
    ["/admin/connections", (p: PageContext) => <ConnectionsPanel onNavigate={p.navigate} />],
    ["/admin/personas", () => <PersonasPanel />],
    [
      "/admin/prompts",
      (p: PageContext) => <AdminPromptsPage onNavigate={p.navigate} />,
    ],
    ["/admin/keys", () => <KeysPage />],
    ["/admin/changelog", () => <ChangelogPage />],
    [
      "/admin/storage",
      (p: PageContext) => <StoragePage onNavigate={p.navigate} />,
    ],
    ["/admin/tags", () => <AdminTagsPage />],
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
  initialTab?: string;
  navigate: (path: string, opts?: { replace?: boolean }) => void;
}

function auditPage(p: PageContext) {
  return (
    <AuditLogPage
      key={p.currentPath}
      initialTab={p.initialTab}
      onNavigate={p.navigate}
    />
  );
}

export function AdminPages({
  route,
  currentPath,
  initialTab,
  adminAssetId,
  onNavigate: navigate,
  onBack,
}: AdminPagesProps) {
  const ctx: PageContext = { currentPath, initialTab, navigate };
  // One resource, or the library it was opened from, in the section that
  // carries authority over every uploader's.
  const resource = adminResourceRoute(route);
  return (
    <>
      {EXACT_PAGES.get(route)?.(ctx)}
      {resource.browsing && (
        <ResourcesPage admin location={currentPath} onNavigate={navigate} />
      )}
      {adminAssetId && (
        <AdminAssetViewerPage assetId={adminAssetId} onNavigate={navigate} />
      )}
      {resource.viewing && (
        <ResourceViewerPage
          resourceId={resource.viewing}
          onBack={() => onBack("/admin/resources")}
          onOpenFolder={(tab, path) =>
            navigate(folderAddress("/admin/resources", tab, path))
          }
          onNavigate={navigate}
          scriptPath={(id) => `/admin/automations/${encodeURIComponent(id)}`}
          sessionPath={(id) => `/admin/sessions/${encodeURIComponent(id)}`}
        />
      )}
      <SubtreeSections route={route} navigate={navigate} onBack={onBack} />
      {isInSection(route, "/admin/users") && (
        <AdminUserRoutes route={route} onNavigate={navigate} onBack={onBack} />
      )}
    </>
  );
}

// CredentialSections are the sections that hold what signs something in.
function CredentialSections({
  route,
  navigate,
  onBack,
}: {
  route: string;
  navigate: AdminPagesProps["onNavigate"];
  onBack: AdminPagesProps["onBack"];
}) {
  return (
    <>
      {route === "/admin/oauth-clients" && <OAuthClientsPage />}
      {isInSection(route, "/admin/secrets") && (
        <AdminSecretRoutes route={route} onNavigate={navigate} onBack={onBack} />
      )}
    </>
  );
}

// SubtreeSections are the sections that own a subtree and match inside it.
// Each is guarded here so mounting one does not fetch the others (#1351).
function SubtreeSections({
  route,
  navigate,
  onBack,
}: {
  route: string;
  navigate: AdminPagesProps["onNavigate"];
  onBack: AdminPagesProps["onBack"];
}) {
  return (
    <>
      {/* ReDoc 3 routes by path: each tag and operation it renders is an
          address under the page (#2769), so the page owns its subtree and
          stays mounted while the reader moves through it. */}
      {isInSection(route, "/admin/api-reference") && <ApiReferencePage />}
      {isInSection(route, "/admin/collections") && (
        <AdminCollectionRoutes route={route} onNavigate={navigate} />
      )}
      {isInSection(route, "/admin/sessions") && (
        <SessionRoutes route={route} onNavigate={navigate} />
      )}
      {isInSection(route, "/admin/calls") && (
        <CallRoutes route={route} onNavigate={navigate} />
      )}
      {isInSection(route, "/admin/automations") && (
        <AdminScriptRoutes route={route} onNavigate={navigate} />
      )}
      {isInSection(route, "/admin/platform-feedback") && (
        <AdminPlatformFeedbackRoutes route={route} onNavigate={navigate} onBack={onBack} />
      )}
      <CredentialSections route={route} navigate={navigate} onBack={onBack} />
      {isInSection(route, "/admin/settings") && (
        <AdminSettingsPage route={route} onNavigate={navigate} />
      )}
      {isInSection(route, "/admin/webhooks") && (
        <AdminWebhookRoutes
          route={route}
          onNavigate={navigate}
          onBack={onBack}
        />
      )}
    </>
  );
}
